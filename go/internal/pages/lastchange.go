// Who changed a page last, for the line under a search result: its last
// commit's author, and whether an assistant made it and which (Who changed
// a page last, in docs/spec/search.md). Kept in memory by the page's path,
// from one pass over the history, newest first, until every page is seen,
// and then from the commits since, which a search asks git for once the
// repository moved: never git per result, nor the history per search.
// Beside it what git says of a page for its view (ChangeFacts).

package pages

import (
	"context"
	"errors"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// LastCommitsSoon starts the scan of the history if it hasn't started (in
// this wiki), without waiting for it: a search starts it before it ranks,
// so that the two overlap.
func (pg *Pages) LastCommitsSoon(rq *shared.Req) {
	if !pg.Cfg.Caps.History {
		return
	}
	lc := &pg.LastCommits
	lc.RLock()
	started := lc.Wiki == pg.Cfg.Data && (lc.done != nil || lc.broken)
	lc.RUnlock()
	if started {
		return
	}
	lc.Lock()
	defer lc.Unlock()
	if lc.Wiki != pg.Cfg.Data {
		lc.Wiki, lc.done, lc.broken = pg.Cfg.Data, nil, false
	}
	if lc.done == nil && !lc.broken {
		// A listing that failed (the request ended) starts nothing: the
		// scan's "no page has a last commit" would stay for every request.
		if files, err := rq.PageListing(pg.Shared); err == nil {
			pg.startScan(files)
		}
	}
}

// WhoChanged: a function saying who made a page's last change (changedBy)
// to rq's user, with the pages' last commits brought up to date with the
// repository first; nil when they aren't known (no git, or the scan is not
// done in time).
func (pg *Pages) WhoChanged(rq *shared.Req) func(slug string, mtime time.Time) string {
	if !pg.Cfg.Caps.History || !pg.LastCommitsNow(rq) {
		return nil
	}
	who := rq.Who()
	return func(slug string, mtime time.Time) string { return pg.changedBy(who, slug, mtime) }
}

// changedBy: "by anna", "by anna and bob" (its co-writers after
// the author and their assistant, history.WrittenBy), "by anna through Claude" (an assistant whose
// connection gave its name, worded as on Changes: CommitMark.Via), "by
// anna's assistant" (a token's, or one that gave none), "by an assistant":
// who made the last commit of the page, as who may be told; "" when that
// isn't known, when the file changed after it (text not committed, a
// checkout: whose isn't known), or when there is nobody to name and no
// assistant (Zonewiki's own commit: CommitAuthor). A
// public wiki's visitor learns no user's name, the author's nor a
// co-writer's (visitorsWith), as in a page's history (PageLog), but
// whether an assistant made it, and which.
func (pg *Pages) changedBy(who access.Asker, slug string, mtime time.Time) string {
	pg.LastCommits.RLock()
	c, ok := pg.LastCommits.Pages[slug+".md"]
	pg.LastCommits.RUnlock()
	// Git keeps whole seconds: a file written in the second it was
	// committed is as committed.
	if !ok || mtime.Unix() > c.At {
		return ""
	}
	name, with := pg.CommitAuthor(c.Author), c.With
	if who.Name == store.Visitor {
		if !history.WrittenFor(people.VisitorAuthor, c.Author, c.Email) {
			name = ""
		}
		with = visitorsWith(with)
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
	if name = history.WrittenBy(name, c.Author, with); name == "" {
		return ""
	}
	return "by " + name
}

// LastCommitsNow brings LastCommits up to date with the repository: the
// first time, a scan of the history (scanLastCommits, waited for until its
// deadline); after that, when the reflog moved, the commits since head
// (lastCommitsSince), or the scan again when head is no longer in the
// history (a reset, a rewrite). False when they aren't known.
func (pg *Pages) LastCommitsNow(rq *shared.Req) bool {
	lc := &pg.LastCommits
	lc.moves.Lock()
	defer lc.moves.Unlock()
	pg.LastCommitsSoon(rq)
	lc.RLock()
	done, deadline := lc.done, lc.deadline
	lc.RUnlock()
	if !pg.scanGave(done, deadline) {
		return false
	}
	h := pg.HistoryStore()
	stamp := ""
	if at, err := h.Stamp(context.Background()); err == nil {
		stamp = at.String() // where it failed: "", as StartScan keeps it, and moved
	}
	lc.RLock()
	head, moved := lc.head, stamp == "" || stamp != lc.stamp
	lc.RUnlock()
	if !moved {
		return true
	}
	now, ok := pg.headOf(h)
	if !ok {
		return false // asked again next time: nothing taken as seen
	}
	if rescan, known := pg.movedSince(h, head, now); !known {
		return false
	} else if rescan {
		return pg.scanAgain(rq)
	}
	lc.Lock()
	if lc.Wiki == pg.Cfg.Data {
		lc.head, lc.stamp = now, stamp
	}
	lc.Unlock()
	return true
}

// movedSince: the versions after head up to now taken in
// (lastCommitsSince), or rescan where the history must be scanned again:
// it had no version at the scan, has none now, or head is no longer in
// now's line (ErrNoVersion); known false where the history couldn't say
// (asked again next time: nothing taken as seen).
func (pg *Pages) movedSince(h storage.History, head, now string) (rescan, known bool) {
	switch {
	case now == head:
		return false, true
	case head == "" || now == "":
		return true, true
	}
	switch err := pg.lastCommitsSince(h, head, now); {
	case errors.Is(err, storage.ErrNoVersion):
		return true, true
	case err != nil:
		return false, false
	}
	return false, true
}

// scanAgain starts the scan of the history again, for rq's pages (none
// where they couldn't be listed), and says whether it gave the pages'
// last commits by its deadline (scanGave).
func (pg *Pages) scanAgain(rq *shared.Req) bool {
	lc := &pg.LastCommits
	lc.Lock()
	if files, err := rq.PageListing(pg.Shared); err == nil && lc.Wiki == pg.Cfg.Data && !lc.broken {
		pg.startScan(files)
	}
	done, deadline := lc.done, lc.deadline
	lc.Unlock()
	return pg.scanGave(done, deadline)
}

// scanGave: whether the scan that closes done (nil: none started) ended
// by its deadline with the pages' last commits: not broken, and not one
// that couldn't read the head (which leaves them not known yet).
func (pg *Pages) scanGave(done chan struct{}, deadline time.Time) bool {
	if done == nil || !history.WaitUntil(done, deadline) {
		return false
	}
	lc := &pg.LastCommits
	lc.RLock()
	defer lc.RUnlock()
	return lc.done == done && !lc.broken
}

// startScan starts a scan of the history in the background, for these
// pages (the ones it looks for); under LastCommits' lock. Until it is done
// the pages' last commits are not known.
func (pg *Pages) startScan(pages []pagefiles.PageFile) {
	lc := &pg.LastCommits
	lc.gen++
	gen, wiki, done := lc.gen, lc.Wiki, make(chan struct{})
	lc.done, lc.deadline, lc.Pages = done, time.Now().Add(history.LastCommitWait), nil
	want := make(map[string]bool, len(pages))
	for _, p := range pages {
		want[p.Slug+".md"] = true
	}
	// The history is taken here, the store's of this wiki, before the
	// scan starts.
	h := pg.HistoryStore()
	go func() {
		defer close(done)
		stamp := ""
		if at, err := h.Stamp(context.Background()); err == nil {
			stamp = at.String() // where it failed: "", which no stamp read later equals
		}
		head, pages, err := pg.scanLastCommits(h, want)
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
// history newest first (a version never before its children), read
// until every one of them is seen (a page never committed: to the
// history's start), within history.ScanTimeout; and the commit it is as
// of. A page whose last change in the history deleted it (a file on disk
// that git no longer has) has none; a merge is no page's last change, as
// git's log without -m gave it no files. No pages and no error where the
// history couldn't say which commit HEAD is at: not known yet (a git that
// timed out once is no broken history). An error where the history
// couldn't be read, never pages without their last commits.
func (pg *Pages) scanLastCommits(h storage.History, want map[string]bool) (string, map[string]history.LastCommit, error) {
	pages := map[string]history.LastCommit{}
	head, ok := pg.headOf(h)
	if !ok {
		return "", nil, nil
	}
	if head == "" || len(want) == 0 {
		return head, pages, nil // no commit yet, or no page
	}
	names := map[string]string{}
	pg.lastCommitGits.Add(1)
	ctx, cancel := context.WithTimeout(context.Background(), history.ScanTimeout)
	defer cancel()
	err := h.Log(ctx, storage.LogAsk{In: storage.Whole(), Upto: storage.Version(head), Files: true}, func(c storage.Change) bool {
		pg.scannedCommits.Add(1)
		if len(c.Parents) > 1 {
			return true
		}
		last := history.LastCommitOf(c, names)
		for _, f := range c.Files {
			if !want[f.Rel] {
				continue
			}
			delete(want, f.Rel) // seen: older commits of it are no news
			if f.How != storage.Removed {
				pages[f.Rel] = last
			}
		}
		return len(want) > 0
	})
	if err != nil {
		return "", nil, err
	}
	return head, pages, nil
}

// lastCommitsSince takes the versions after head up to now into
// LastCommits: newest first, a page's first is its last; a page deleted
// is no longer there; a merge changes none, as git's log without -m gave
// it no files. ErrNoVersion where head is not in now's line (a reset, a
// rewrite: the scan again); another error where the history couldn't
// say, or the pages' last commits are another wiki's or not known.
func (pg *Pages) lastCommitsSince(h storage.History, head, now string) error {
	type change struct {
		history.LastCommit
		gone bool
	}
	changes := map[string]change{}
	names := map[string]string{}
	pg.lastCommitGits.Add(1)
	ask := storage.LogAsk{In: storage.Whole(), After: storage.Version(head), Upto: storage.Version(now), Files: true}
	err := h.Log(context.Background(), ask, func(c storage.Change) bool {
		if len(c.Parents) > 1 {
			return true
		}
		last := history.LastCommitOf(c, names)
		for _, f := range c.Files {
			if _, seen := changes[f.Rel]; seen || !strings.HasSuffix(f.Rel, ".md") {
				continue
			}
			changes[f.Rel] = change{last, f.How == storage.Removed}
		}
		return true
	})
	if err != nil {
		return err
	}
	lc := &pg.LastCommits
	lc.Lock()
	defer lc.Unlock()
	if lc.Wiki != pg.Cfg.Data || lc.Pages == nil {
		return errors.New("the pages' last commits are not known")
	}
	for name, c := range changes {
		if c.gone {
			delete(lc.Pages, name)
		} else {
			lc.Pages[name] = c.LastCommit
		}
	}
	return nil
}

// headOf: the version the history is at; "" for none yet, ok false where
// it couldn't say. Counted.
func (pg *Pages) headOf(h storage.History) (string, bool) {
	pg.lastCommitGits.Add(1)
	ctx, cancel := context.WithTimeout(context.Background(), history.GitTimeout)
	defer cancel()
	v, err := h.Head(ctx)
	return string(v), err == nil
}
