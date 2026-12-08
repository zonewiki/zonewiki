// Who changed a page last, for the line under a search result: its last
// commit's author, and whether an assistant made it and which (Who changed
// a page last, in docs/spec/search.md). Kept in memory by the page's path,
// from one pass over the history, newest first, until every page is seen,
// and then from the commits since, which a search asks git for once the
// repository moved: never git per result, nor the history per search.
// Beside it what git says of a page for its view (ChangeFacts).

package wiki

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
)

// lastCommit: what a page's last commit says of who made it.
type lastCommit struct {
	author    string // the commit's author as git has it (CommitAuthor says whether it is shown)
	assistant string // the connection an assistant made it through (CommitMark.Assistant), "" for none
	at        int64  // when it was committed (the committer's time, unix seconds)
	sha       string // the commit (a diff of it is a look at the page as it is: LookedAt)
}

// LastCommitWait: how long after the scan of the history started
// (scanLastCommits) a search waits for it before its results go without
// who changed them; the scan goes on, and later searches have it. A
// history of 5,000 commits takes some 40 ms, one of 100,000 two seconds
// (BenchmarkWhoChanged).
var LastCommitWait = time.Second

// scanTimeout: the most a scan of the history may take.
const scanTimeout = 10 * time.Minute

// LastCommitFormat: what the scan and the moves read of a commit: its
// hash, its author, its time and its trailers that say whether an assistant made it
// and which (markFormat, commitMarkOf).
const LastCommitFormat = "--format=\x1e%H\x1f%an\x1f%ct\x1f" + markFormat

// LastCommitsSoon starts the scan of the history if it hasn't started (in
// this wiki), without waiting for it: a search starts it before it ranks,
// so that the two overlap.
func (wk *Wiki) LastCommitsSoon(rq *Req) {
	if !wk.Cfg.GitEnabled {
		return
	}
	lc := &wk.LastCommits
	lc.RLock()
	started := lc.Wiki == wk.Cfg.Data && (lc.done != nil || lc.broken)
	lc.RUnlock()
	if started {
		return
	}
	lc.Lock()
	defer lc.Unlock()
	if lc.Wiki != wk.Cfg.Data {
		lc.Wiki, lc.done, lc.broken = wk.Cfg.Data, nil, false
	}
	if lc.done == nil && !lc.broken {
		wk.startScan(rq.PageFiles(wk))
	}
}

// WhoChanged: a function saying who made a page's last change (changedBy)
// to rq's user, with the pages' last commits brought up to date with the
// repository first; nil when they aren't known (no git, or the scan is not
// done in time).
func (wk *Wiki) WhoChanged(rq *Req) func(slug string, mtime time.Time) string {
	if !wk.Cfg.GitEnabled || !wk.lastCommitsNow(rq) {
		return nil
	}
	who := rq.Who()
	return func(slug string, mtime time.Time) string { return wk.changedBy(who, slug, mtime) }
}

// changedBy: "by anna", "by anna through Claude" (an assistant whose
// connection gave its name, worded as on Changes: CommitMark.Via), "by
// anna's assistant" (a token's, or one that gave none), "by an assistant":
// who made the last commit of the page, as who may be told; "" when that
// isn't known, when the file changed after it (text not committed, a
// checkout: whose isn't known), or when there is nobody to name and no
// assistant (Zonewiki's own commit, a wiki without users: CommitAuthor). A
// public wiki's visitor learns no user's name, as in a page's history
// (PageLog), but whether an assistant made it, and which.
func (wk *Wiki) changedBy(who Asker, slug string, mtime time.Time) string {
	wk.LastCommits.RLock()
	c, ok := wk.LastCommits.Pages[slug+".md"]
	wk.LastCommits.RUnlock()
	// Git keeps whole seconds: a file written in the second it was
	// committed is as committed.
	if !ok || mtime.Unix() > c.at {
		return ""
	}
	name := wk.CommitAuthor(c.author)
	if who.Name == Visitor && c.author != people.VisitorAuthor {
		name = ""
	}
	if m := (CommitMark{Assistant: c.assistant}); m.ByAssistant() {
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

// lastCommitsNow brings LastCommits up to date with the repository: the
// first time, a scan of the history (scanLastCommits, waited for until its
// deadline); after that, when the reflog moved, the commits since head
// (lastCommitsSince), or the scan again when head is no longer in the
// history (a reset, a rewrite). False when they aren't known.
func (wk *Wiki) lastCommitsNow(rq *Req) bool {
	lc := &wk.LastCommits
	lc.moves.Lock()
	defer lc.moves.Unlock()
	wk.LastCommitsSoon(rq)
	lc.RLock()
	done, deadline := lc.done, lc.deadline
	lc.RUnlock()
	if done == nil || !waitUntil(done, deadline) {
		return false
	}
	stamp, stamped := reflogStamp(wk.Cfg.Data)
	lc.RLock()
	head, moved, broken := lc.head, !stamped || stamp != lc.stamp, lc.broken
	lc.RUnlock()
	if broken {
		return false
	}
	if !moved {
		return true
	}
	now := wk.headOf(wk.WikiRepo())
	switch {
	case now == head:
	case head != "" && now != "" && wk.lastCommitGit("merge-base", "--is-ancestor", head, now).Code == 0:
		if !wk.lastCommitsSince(head, now) {
			return false
		}
	default:
		lc.Lock()
		if lc.Wiki == wk.Cfg.Data && !lc.broken {
			wk.startScan(rq.PageFiles(wk))
		}
		done, deadline = lc.done, lc.deadline
		lc.Unlock()
		return waitUntil(done, deadline)
	}
	lc.Lock()
	if lc.Wiki == wk.Cfg.Data {
		lc.head, lc.stamp = now, stamp
	}
	lc.Unlock()
	return true
}

// waitUntil: done is closed by then.
func waitUntil(done chan struct{}, deadline time.Time) bool {
	select {
	case <-done:
		return true
	default:
	}
	t := time.NewTimer(time.Until(deadline))
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
		return false
	}
}

// startScan starts a scan of the history in the background, for these
// pages (the ones it looks for); under LastCommits' lock. Until it is done
// the pages' last commits are not known.
func (wk *Wiki) startScan(pages []PageFile) {
	lc := &wk.LastCommits
	lc.gen++
	gen, wiki, done := lc.gen, lc.Wiki, make(chan struct{})
	lc.done, lc.deadline, lc.Pages = done, time.Now().Add(LastCommitWait), nil
	want := make(map[string]bool, len(pages))
	for _, p := range pages {
		want[p.Slug+".md"] = true
	}
	// The repository is taken here, by its folder, before the scan starts.
	repo := wk.WikiRepo()
	go func() {
		defer close(done)
		stamp, _ := reflogStamp(repo.Dir)
		head, pages, err := wk.scanLastCommits(repo, want)
		lc.Lock()
		defer lc.Unlock()
		if lc.gen != gen || lc.Wiki != wiki {
			return // another wiki's (a test's), or another scan's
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
// longer has) has none.
func (wk *Wiki) scanLastCommits(repo gitrepo.Repo, want map[string]bool) (string, map[string]lastCommit, error) {
	pages := map[string]lastCommit{}
	head := wk.headOf(repo)
	if head == "" || len(want) == 0 {
		return head, pages, nil // no commit yet, or no page
	}
	names := map[string]string{}
	wk.lastCommitGits.Add(1)
	res := repo.Stream(context.Background(), gitrepo.Call{Timeout: scanTimeout}, func(out io.Reader) bool {
		return eachLogRecord(out, func(r LogRecord) bool {
			wk.scannedCommits.Add(1)
			c, ok := lastCommitOf(r.Head, names)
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
	}, "log", "-z", "--name-status", "--no-renames", LastCommitFormat, head, "--")
	if res.Code != 0 {
		return "", nil, fmt.Errorf("git log: %s", strings.TrimSpace(res.Stderr))
	}
	return head, pages, nil
}

// lastCommitsSince takes the commits from head to now into LastCommits:
// newest first, a page's first is its last; a page deleted is no longer
// there. False when git fails.
func (wk *Wiki) lastCommitsSince(head, now string) bool {
	r := wk.lastCommitGit("log", "-z", "--name-status", "--no-renames", LastCommitFormat, head+".."+now, "--")
	if r.Code != 0 {
		return false
	}
	type change struct {
		lastCommit
		gone bool
	}
	changes := map[string]change{}
	names := map[string]string{}
	for _, record := range LogRecords(r.Stdout) {
		c, ok := lastCommitOf(record.Head, names)
		for i := 0; ok && i+1 < len(record.Fields); i += 2 {
			name := record.Fields[i+1]
			if _, seen := changes[name]; seen || !strings.HasSuffix(name, ".md") {
				continue
			}
			changes[name] = change{c, record.Fields[i] == "D"}
		}
	}
	lc := &wk.LastCommits
	lc.Lock()
	defer lc.Unlock()
	if lc.Wiki != wk.Cfg.Data || lc.Pages == nil {
		return false
	}
	for name, c := range changes {
		if c.gone {
			delete(lc.Pages, name)
		} else {
			lc.Pages[name] = c.lastCommit
		}
	}
	return true
}

// lastCommitOf: a commit as LastCommitFormat gives it. names keeps one
// copy of each author's and assistant's name for all of a scan's pages.
func lastCommitOf(head string, names map[string]string) (lastCommit, bool) {
	parts := strings.SplitN(head, "\x1f", 5)
	if len(parts) != 5 {
		return lastCommit{}, false
	}
	sha, parts := parts[0], parts[1:]
	mark := commitMarkOf(parts[2], parts[3])
	at, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return lastCommit{}, false
	}
	one := func(s string) string {
		if n, ok := names[s]; ok {
			return n
		}
		s = strings.Clone(s)
		names[s] = s
		return s
	}
	return lastCommit{author: one(parts[0]), assistant: one(mark.Assistant), at: at, sha: strings.Clone(sha)}, true
}

// headOf: the commit a repository is at; "" for none yet.
func (wk *Wiki) headOf(repo gitrepo.Repo) string {
	wk.lastCommitGits.Add(1)
	r := repo.Run(context.Background(), gitrepo.Call{Timeout: GitTimeout}, "rev-parse", "-q", "--verify", "HEAD^{commit}")
	return strings.TrimSpace(r.Stdout)
}

// lastCommitGit: RunGit, counted.
func (wk *Wiki) lastCommitGit(args ...string) GitResult {
	wk.lastCommitGits.Add(1)
	return wk.RunGit(args...)
}

// reflogStamp: the time and size of the reflog of the wiki in that folder,
// which every commit, reset, checkout and pull changes, Zonewiki's and a
// terminal's alike; false without one (git is asked each time then).
func reflogStamp(wiki string) (string, bool) {
	st, err := os.Stat(filepath.Join(wiki, ".git", "logs", "HEAD"))
	if err != nil {
		return "", false
	}
	return strconv.FormatInt(st.ModTime().UnixNano(), 10) + "/" + strconv.FormatInt(st.Size(), 10), true
}

// ChangeFacts: what git says of a page: it has changes not committed
// (dirty), or its last commit's time; neither for
// a page git doesn't know. stamp: what they were found under.
type ChangeFacts struct {
	Stamp string
	Dirty bool
	At    time.Time
}
