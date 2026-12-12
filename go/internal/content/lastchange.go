// Who changed a page last, for the line under a search result: its last
// commit's author, and whether an assistant made it and which (Who changed
// a page last, in docs/spec/search.md). Kept in memory by the page's path,
// from one pass over the history, newest first, until every page is seen,
// and then from the commits since, which a search asks git for once the
// repository moved: never git per result, nor the history per search.
// Beside it what git says of a page for its view (ChangeFacts).

package content

import (
	"context"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// LastCommitsSoon starts the scan of the history if it hasn't started (in
// this wiki), without waiting for it: a search starts it before it ranks,
// so that the two overlap.
func (cn *Content) LastCommitsSoon(rq *Req) {
	if !cn.Cfg.GitEnabled {
		return
	}
	lc := &cn.LastCommits
	lc.RLock()
	started := lc.Wiki == cn.Cfg.Data && (lc.done != nil || lc.broken)
	lc.RUnlock()
	if started {
		return
	}
	lc.Lock()
	defer lc.Unlock()
	if lc.Wiki != cn.Cfg.Data {
		lc.Wiki, lc.done, lc.broken = cn.Cfg.Data, nil, false
	}
	if lc.done == nil && !lc.broken {
		// A listing that failed (the request ended) starts nothing: the
		// scan's "no page has a last commit" would stay for every request.
		if files, err := rq.listedPages(cn); err == nil {
			cn.startScan(files)
		}
	}
}

// WhoChanged: a function saying who made a page's last change (changedBy)
// to rq's user, with the pages' last commits brought up to date with the
// repository first; nil when they aren't known (no git, or the scan is not
// done in time).
func (cn *Content) WhoChanged(rq *Req) func(slug string, mtime time.Time) string {
	if !cn.Cfg.GitEnabled || !cn.LastCommitsNow(rq) {
		return nil
	}
	who := rq.Who()
	return func(slug string, mtime time.Time) string { return cn.changedBy(who, slug, mtime) }
}

// changedBy: "by anna", "by anna through Claude" (an assistant whose
// connection gave its name, worded as on Changes: CommitMark.Via), "by
// anna's assistant" (a token's, or one that gave none), "by an assistant":
// who made the last commit of the page, as who may be told; "" when that
// isn't known, when the file changed after it (text not committed, a
// checkout: whose isn't known), or when there is nobody to name and no
// assistant (Zonewiki's own commit: CommitAuthor). A
// public wiki's visitor learns no user's name, as in a page's history
// (PageLog), but whether an assistant made it, and which.
func (cn *Content) changedBy(who access.Asker, slug string, mtime time.Time) string {
	cn.LastCommits.RLock()
	c, ok := cn.LastCommits.Pages[slug+".md"]
	cn.LastCommits.RUnlock()
	// Git keeps whole seconds: a file written in the second it was
	// committed is as committed.
	if !ok || mtime.Unix() > c.At {
		return ""
	}
	name := cn.CommitAuthor(c.Author)
	if who.Name == store.Visitor && !history.WrittenFor(people.VisitorAuthor, c.Author, c.Email) {
		name = ""
	}
	if m := (history.CommitMark{Assistant: c.Assistant}); m.ByAssistant() {
		switch {
		case name == "":
			name = "an assistant"
		case m.Via() == "":
			name += "'s assistant"
		}
		if m.Via() != "" {
			name += " through " + m.Via()
		}
	}
	if name == "" {
		return ""
	}
	return "by " + name
}

// LastCommitsNow brings LastCommits up to date with the repository: the
// first time, a scan of the history (scanLastCommits, waited for until its
// deadline); after that, when the reflog moved, the commits since head
// (lastCommitsSince), or the scan again when head is no longer in the
// history (a reset, a rewrite). False when they aren't known.
func (cn *Content) LastCommitsNow(rq *Req) bool {
	lc := &cn.LastCommits
	lc.moves.Lock()
	defer lc.moves.Unlock()
	cn.LastCommitsSoon(rq)
	lc.RLock()
	done, deadline := lc.done, lc.deadline
	lc.RUnlock()
	if !cn.scanGave(done, deadline) {
		return false
	}
	stamp := ""
	if at, err := cn.HistoryReader().Stamp(context.Background()); err == nil {
		stamp = at.String() // where it failed: "", as startScan keeps it, and moved
	}
	lc.RLock()
	head, moved := lc.head, stamp == "" || stamp != lc.stamp
	lc.RUnlock()
	if !moved {
		return true
	}
	now, ok := cn.headOf(cn.HistoryReader())
	switch {
	case !ok:
		return false // asked again next time: nothing taken as seen
	case now == head:
	case head != "" && now != "" && cn.isAncestorCounted(head, now):
		if !cn.lastCommitsSince(head, now) {
			return false
		}
	default:
		lc.Lock()
		if files, err := rq.listedPages(cn); err == nil && lc.Wiki == cn.Cfg.Data && !lc.broken {
			cn.startScan(files)
		}
		done, deadline = lc.done, lc.deadline
		lc.Unlock()
		return cn.scanGave(done, deadline)
	}
	lc.Lock()
	if lc.Wiki == cn.Cfg.Data {
		lc.head, lc.stamp = now, stamp
	}
	lc.Unlock()
	return true
}

// scanGave: whether the scan that closes done (nil: none started) ended
// by its deadline with the pages' last commits: not broken, and not one
// that couldn't read the head (which leaves them not known yet).
func (cn *Content) scanGave(done chan struct{}, deadline time.Time) bool {
	if done == nil || !history.WaitUntil(done, deadline) {
		return false
	}
	lc := &cn.LastCommits
	lc.RLock()
	defer lc.RUnlock()
	return lc.done == done && !lc.broken
}

// startScan starts a scan of the history in the background, for these
// pages (the ones it looks for); under LastCommits' lock. Until it is done
// the pages' last commits are not known.
func (cn *Content) startScan(pages []pagefiles.PageFile) {
	lc := &cn.LastCommits
	lc.gen++
	gen, wiki, done := lc.gen, lc.Wiki, make(chan struct{})
	lc.done, lc.deadline, lc.Pages = done, time.Now().Add(history.LastCommitWait), nil
	want := make(map[string]bool, len(pages))
	for _, p := range pages {
		want[p.Slug+".md"] = true
	}
	// The repository is taken here, by its folder, before the scan starts.
	repo := cn.HistoryReader()
	go func() {
		defer close(done)
		stamp := ""
		if at, err := repo.Stamp(context.Background()); err == nil {
			stamp = at.String() // where it failed: "", which no stamp read later equals
		}
		head, pages, err := cn.scanLastCommits(repo, want)
		lc.Lock()
		defer lc.Unlock()
		if lc.gen != gen || lc.Wiki != wiki {
			return // another wiki's (a test's), or another scan's
		}
		if err == nil && pages == nil {
			lc.done = nil // the head not known: the next ask starts the scan again
			return
		}
		if err != nil {
			oplog.Logf("could not read who changed the pages last (%v): search results don't say until Zonewiki starts again", err)
			lc.broken = true
			return
		}
		lc.head, lc.stamp, lc.Pages = head, stamp, pages
	}()
}

// scanLastCommits: the last commit of each of the pages wanted, from the
// history newest first, read until every one of them is seen (a page never
// committed: to the history's start); and the commit it is as of. A page
// whose last change in the history deleted it (a file on disk that git no
// longer has) has none. No pages and no error where git couldn't say
// which commit HEAD is at: not known yet (a git that timed out once is no
// broken history).
func (cn *Content) scanLastCommits(repo store.HistoryReader, want map[string]bool) (string, map[string]history.LastCommit, error) {
	pages := map[string]history.LastCommit{}
	head, ok := cn.headOf(repo)
	if !ok {
		return "", nil, nil
	}
	if head == "" || len(want) == 0 {
		return head, pages, nil // no commit yet, or no page
	}
	names := map[string]string{}
	cn.lastCommitGits.Add(1)
	err := repo.Changes("", head, func(r history.LogRecord) bool {
		cn.scannedCommits.Add(1)
		c, ok := history.LastCommitOf(r.Head, names)
		for i := 0; ok && i+1 < len(r.Fields); i += 2 {
			name := r.Fields[i+1]
			if !want[name] {
				continue
			}
			delete(want, name) // seen: older commits of it are no news
			if r.Fields[i] != "D" {
				pages[name] = c
			}
		}
		return len(want) == 0
	})
	if err != nil {
		return "", nil, err
	}
	return head, pages, nil
}

// lastCommitsSince takes the commits from head to now into LastCommits:
// newest first, a page's first is its last; a page deleted is no longer
// there. False when git fails.
func (cn *Content) lastCommitsSince(head, now string) bool {
	type change struct {
		history.LastCommit
		gone bool
	}
	changes := map[string]change{}
	names := map[string]string{}
	cn.lastCommitGits.Add(1)
	err := cn.HistoryReader().Changes(head, now, func(record history.LogRecord) bool {
		c, ok := history.LastCommitOf(record.Head, names)
		for i := 0; ok && i+1 < len(record.Fields); i += 2 {
			name := record.Fields[i+1]
			if _, seen := changes[name]; seen || !strings.HasSuffix(name, ".md") {
				continue
			}
			changes[name] = change{c, record.Fields[i] == "D"}
		}
		return false
	})
	if err != nil {
		return false
	}
	lc := &cn.LastCommits
	lc.Lock()
	defer lc.Unlock()
	if lc.Wiki != cn.Cfg.Data || lc.Pages == nil {
		return false
	}
	for name, c := range changes {
		if c.gone {
			delete(lc.Pages, name)
		} else {
			lc.Pages[name] = c.LastCommit
		}
	}
	return true
}

// headOf: the commit a repository is at; "" for none yet, ok false where
// git couldn't say. Counted.
func (cn *Content) headOf(repo store.HistoryReader) (string, bool) {
	cn.lastCommitGits.Add(1)
	return repo.Head()
}

// isAncestorCounted: whether the commit a is in b's history, as git says
// it (IsAncestor); false where it couldn't. Counted.
func (cn *Content) isAncestorCounted(a, b string) bool {
	cn.lastCommitGits.Add(1)
	is, ok := cn.IsAncestor(a, b)
	return is && ok
}
