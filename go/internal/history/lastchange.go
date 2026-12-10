// A page's last commit as the history pass reads it (LastCommit, its
// stamp and wait), and what git says of a page (ChangeFacts); the wiki's
// lastchange.go keeps them by page.

package history

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// LastCommit: what a page's last commit says of who made it.
type LastCommit struct {
	Author    string // the commit's author as git has it (CommitAuthor says whether it is shown)
	Email     string `json:"-"` // the author's address, for WrittenFor alone
	Assistant string // the connection an assistant made it through (CommitMark.Assistant), "" for none
	At        int64  // when it was committed (the committer's time, unix seconds)
	Sha       string // the commit (a diff of it is a look at the page as it is: LookedAt)
}

// LastCommitWait: how long after the scan of the history started
// (scanLastCommits) a search waits for it before its results go without
// who changed them; the scan goes on, and later searches have it. A
// history of 5,000 commits takes some 40 ms, one of 100,000 two seconds
// (BenchmarkWhoChanged).
var LastCommitWait = time.Second

// ScanTimeout: the most a scan of the history may take.
const ScanTimeout = 10 * time.Minute

// LastCommitFormat: what the scan and the moves read of a commit: its
// hash, its author's name and address, its time and its trailers that say whether an assistant made it
// and which (MarkFormat, CommitMarkOf).
const LastCommitFormat = "--format=\x1e%H\x1f%an\x1f%ae\x1f%ct\x1f" + MarkFormat

// WaitUntil: done is closed by then.
func WaitUntil(done chan struct{}, deadline time.Time) bool {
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

// LastCommitOf: a commit as LastCommitFormat gives it. names keeps one
// copy of each author's and assistant's name for all of a scan's pages.
func LastCommitOf(head string, names map[string]string) (LastCommit, bool) {
	parts := strings.SplitN(head, "\x1f", 6)
	if len(parts) != 6 {
		return LastCommit{}, false
	}
	sha, parts := parts[0], parts[1:]
	mark := CommitMarkOf(parts[3], parts[4])
	at, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		return LastCommit{}, false
	}
	one := func(s string) string {
		if n, ok := names[s]; ok {
			return n
		}
		s = strings.Clone(s)
		names[s] = s
		return s
	}
	return LastCommit{Author: one(parts[0]), Email: one(parts[1]), Assistant: one(mark.Assistant), At: at, Sha: strings.Clone(sha)}, true
}

// ReflogStamp: the time and size of the reflog of the wiki in that folder,
// which every commit, reset, checkout and pull changes, Zonewiki's and a
// terminal's alike; false without one (git is asked each time then).
func ReflogStamp(wiki string) (string, bool) {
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
