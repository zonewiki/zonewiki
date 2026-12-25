// A page's last commit as the history pass reads it (LastCommit, its
// wait), and what git says of a page (ChangeFacts); the wiki's
// lastchange.go keeps them by page.

package history

import (
	"strings"
	"time"
	"zonewiki/internal/storage"
)

// LastCommit: what a page's last commit says of who made it.
type LastCommit struct {
	Author    string // the commit's author as git has it (CommitAuthor says whether it is shown)
	Email     string `json:"-"` // the author's address, for WrittenFor alone
	Assistant string // the connection an assistant made it through (CommitMark.Assistant), "" for none
	// With: its co-writers (CommitMark.With); nil for none. Never encoded
	// as JSON: a reader may not be told them (a public wiki's visitor).
	With []string `json:"-"`
	At   int64    // when it was committed (the committer's time, unix seconds)
	Sha  string   // the commit (a diff of it is a look at the page as it is: LookedAt)
}

// LastChangeDir: the last-change table's folder in .zone (design-6c 8,
// D6): last-change/<key>.json a store's, written by Zonewiki 0.9's change to
// a repository per space from the old history and only read here, since a store's first commit is Zonewiki's and names
// nobody who wrote its pages. Out of git: it names authors and their
// addresses, which no member of a space reads from a clone.
const LastChangeDir = "last-change"

// LastChange: a row of the last-change table: a page's last commit in the
// history before that change, as LastCommit says it, but every field
// encoded (Email and With too, which LastCommit never encodes: they are
// read back as they were, so that a visitor is told no more than before).
type LastChange struct {
	Author    string   `json:"author"`
	Email     string   `json:"email,omitempty"`
	Assistant string   `json:"assistant,omitempty"`
	With      []string `json:"with,omitempty"`
	At        int64    `json:"at"`
	Sha       string   `json:"sha"` // the old commit's, in the archive's history
}

// LastChangeTable: a store's last-change table: Root, the first commit
// that change gave the store's repository, and Pages, the rows by each
// page's rel inside the store. A row says who changed a page only where
// the page's last commit is Root: a repository made again later (its
// .git lost, a space deleted and made again under the same key) has
// another first commit, and its pages name no one from the table.
type LastChangeTable struct {
	Root  string                `json:"root"`
	Pages map[string]LastChange `json:"pages"`
}

// Commit: the row as the last commit it was read from.
func (c LastChange) Commit() LastCommit {
	return LastCommit{Author: c.Author, Email: c.Email, Assistant: c.Assistant, With: c.With, At: c.At, Sha: c.Sha}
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

// LastCommitOf: the version c as a page's last commit (its trailers read
// for the assistant and the co-writers: CommitMarkOfMessage). names keeps one copy of each
// author's and assistant's name for all of a scan's pages.
func LastCommitOf(c storage.Change, names map[string]string) LastCommit {
	one := func(s string) string {
		if n, ok := names[s]; ok {
			return n
		}
		s = strings.Clone(s)
		names[s] = s
		return s
	}
	m := CommitMarkOfMessage(c.Message)
	var with []string
	for _, w := range m.With {
		with = append(with, one(w))
	}
	return LastCommit{Author: one(c.Author), Email: one(c.Email), Assistant: one(m.Assistant), With: with,
		At: c.At.Unix(), Sha: strings.Clone(string(c.ID))}
}

// ChangeFacts: what git says of a page: it has changes not committed
// (dirty), or its last commit's time; neither for
// a page git doesn't know. stamp: what they were found under. OnlyTicks:
// dirty, and apart from its newest version by ticks alone
// (Pages.DraftOnlyTicks), so its view names no writer. Ignored: git ignores
// its file (Shared.GitIgnored): never dirty, no version is kept of it. Unknown: git
// couldn't say, so nothing is promised of its versions (and nothing kept).
type ChangeFacts struct {
	Stamp     string
	Dirty     bool
	OnlyTicks bool
	Ignored   bool
	Unknown   bool
	At        time.Time
}
