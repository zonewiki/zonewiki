// The wiki's history as a store keeps it (storage plan, B4.4b and B6.4):
// its stamp, its versions newest first (Log), one version whole (Change),
// a file as a version had it (TextAt, OpenAt), what changed between two
// (Diff), what was taken away (Deleted), and what is not yet in a version
// (Unversioned). Facts only: who sees which file of a version is decided
// above the store.

package storage

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"time"
)

// ErrNoVersion: the version asked for is not one the store knows (or not
// in the line asked about: LogAsk.After, DeletedAsk.After). Never a
// failure: a store that could not say answers another error.
var ErrNoVersion = errors.New("no such version")

// How: what a version did to a file, as git's letters.
type How byte

const (
	// Added: the file is new in the version (or, Unversioned, added but
	// not yet in a version).
	Added How = 'A'
	// Changed: its text changed.
	Changed How = 'M'
	// Removed: the version took it away.
	Removed How = 'D'
	// Moved: it came from FileChange.From (only with LogAsk.Moves).
	Moved How = 'R'
	// Untracked: an Unversioned file never versioned, apart from Added.
	Untracked How = '?'
	// Ignored: an Unversioned file the store takes into no version (git's
	// .gitignore; only with UnversionedAsk.Ignored). One a version already
	// has is taken in like any other, and is never Ignored.
	Ignored How = '!'
)

// FileChange: one file a version changed.
type FileChange struct {
	Rel  string
	How  How
	From string // How Moved: the rel it came from (only with LogAsk.Moves; else a move is a Removed and an Added)
	// Added, Deleted: its lines (only with LogAsk.Lines, and only for the
	// asked Rel's change; a move's as a rename counts them, the lines it
	// changed; of the file's own text, whatever a committed attribute or
	// the store's config makes of it; -1 where binary).
	Added, Deleted int
}

// Change: one version.
type Change struct {
	ID      Version
	Parents []Version // one; none for the first; two or more for a merge a remote brought
	Author  string    // as written
	Email   string
	At      time.Time // when it was made (git: committed)
	// AuthorAt: when its author wrote it, in the author's own offset (git:
	// the author date; a version a remote brought, or rebased, has another
	// than At).
	AuthorAt time.Time
	Message  string       // whole, with its trailers
	Files    []FileChange // LogAsk.Files, and from Change: every file of the version, whatever the ask's scope picked
}

// LogAsk: which versions Log hands out.
type LogAsk struct {
	Rel    string    // one file's versions, at this name only (not followed through moves); or, with Rel "":
	In     Scope     // the versions that changed something in it (Whole(): every version, one that changed no file too); the zero Scope: none, the store asks nothing
	Fold   bool      // In's folders compared in any case (ASCII), a file at a folder's own name counted as in it
	Author string    // only versions this user wrote or co-wrote ("name <name@zone>" in the message, in any case, as in a CoWriterTrailer; one that only quotes it too: who must know asks history.CommitMarkOfMessage, as HistoryHas does)
	Since  time.Time // only what landed at or after it
	After  Version   // only what landed after it, exclusive; not in Upto's line: ErrNoVersion
	Upto   Version   // the newest one asked for, inclusive ("" the newest); ErrNoVersion where unknown
	Before Version   // only what landed before it, exclusive; with Upto "" only
	Max    int       // 0: all
	Files  bool      // fill Change.Files
	Moves  bool      // a move as Moved with From, not Removed and Added
	Lines  bool      // count the lines of the Rel's change (with Rel only: ErrUnsupported else)
}

// CoWriterTrailer: the trailer line a version's message carries for a
// co-writer, the user name (store's LandWrites writes it, history's
// CommitMarkOf reads it): git's Co-authored-by key, the name and the
// address Zonewiki writes for it (history.AuthorEmail). LogAsk.Author
// finds the version by its name and address.
func CoWriterTrailer(name string) string {
	return "Co-authored-by: " + name + " <" + name + "@zone>"
}

// ChangesAsk: how Changes reads its versions.
type ChangesAsk struct {
	Moves bool // a move as Moved with From, as Change finds it; else a Removed and an Added
}

// DiffAsk: two versions of a file, or of a file and what is there now.
type DiffAsk struct {
	From, To       Version // To "": what is there now; From "": To's first parent (for To "": the newest version)
	FromRel, ToRel string  // ToRel "": FromRel
}

// Removal: a file a version took away, or moved away.
type Removal struct {
	Version Version // the version that took it away
	Parent  Version // its first parent, which has the last text
	At      time.Time
	Rel     string
	To      string // moved there; "" removed
	Text    string // the last text (DeletedAsk.Texts)
	// TextErr: nil, Text is it; ErrNotExist: Parent has no such file;
	// another: it could not be read, never to be read as "none".
	TextErr error
}

// At: a file as a version has it (TextsAt).
type At struct {
	Version Version
	Rel     string
}

// DeletedAsk: which removals Deleted hands out.
type DeletedAsk struct {
	Rel   string  // one file; or
	In    Scope   // the zero Scope: none
	After Version // only after it ("" all); not in the newest one's line: ErrNoVersion
	Texts bool    // fill Removal.Text and TextErr
}

// UnversionedAsk: one file (Rel), or a part of the wiki (In); the zero
// Scope with Rel "": none.
type UnversionedAsk struct {
	Rel     string
	In      Scope
	Ignored bool // also the files the store takes into no version (How Ignored); a store that takes every file has none
	// Strict, with In: beside the files a Skipped names the folders In reaches
	// that couldn't be opened, whose files are left out, and in its Entries the
	// files that couldn't be looked at; else both are left out untold.
	// A store that keeps no files in folders has none.
	Strict bool
}

// Unversioned: a file not as its newest version has it.
type Unversioned struct {
	Rel string
	How How // Changed, Added (not yet in a version), Untracked (never versioned), Removed, Ignored
	// Writers: who wrote the text not in a version yet, each once, the
	// last writer last; none: not known (a hand edit, Zonewiki's own).
	// Never "" among them. A store hands out a copy, which the caller may
	// keep and change.
	Writers []string
	// Since: the wall time of the last write that left the text
	// unversioned; zero: not known (a hand edit on disk, or the git
	// store's drafts lost by a restart).
	Since time.Time
}

// Writer: the last of u's Writers, the name a commit of the text
// carries; "" for none.
func (u Unversioned) Writer() string {
	if len(u.Writers) == 0 {
		return ""
	}
	return u.Writers[len(u.Writers)-1]
}

// JoinWriters: the Writers of a draft that had before, once user wrote
// it: user moved to the end ("" joins none: Zonewiki's own write leaves
// the set as it was), a new slice, no longer than it needs (before is
// never changed, nor appended to by a caller of the one handed out).
func JoinWriters(before []string, user string) []string {
	joined := make([]string, 0, len(before)+1)
	for _, w := range before {
		if w != user && w != "" {
			joined = append(joined, w)
		}
	}
	if user != "" {
		joined = append(joined, user)
	}
	if len(joined) == 0 {
		return nil
	}
	return slices.Clip(joined)
}

// History: what a store says of the versions it keeps. Each method takes
// a context; a store's own time limit holds only where it has no deadline.
// A version unknown is ErrNoVersion, a file not in a known version
// ErrNotExist, and anything else (a failed or timed-out read, a damaged
// object) another error, never one of those. A walk (Log, Deleted) hands
// out until see answers false, which is no error; an error after some see
// calls means the walk was not whole, and what it handed out is dropped.
type History interface {
	// Head: the newest version; "" with nil: none yet.
	Head(ctx context.Context) (Version, error)
	// Stamp: one stamp for "the log may have changed, or what the store
	// left unversioned may have": equal stamps say neither did, as far as
	// the store can tell. It does not speak for a hand edit (a file changed
	// on disk, no version made): a cache of a page's facts is keyed by it
	// and by the page's own stamp, both. An error where the store can't
	// say, never a stamp taken for "unchanged": the caller asks again.
	Stamp(ctx context.Context) (Stamp, error)
	// Log: the versions ask picks, newest first, a version never before
	// its children. A merge's Files are those against each parent, each
	// file once, as Change's.
	Log(ctx context.Context, ask LogAsk, see func(Change) bool) error
	// Change: the version v (or the short form the store shows, as
	// ShortVersion), its Files filled, moves found.
	Change(ctx context.Context, v Version) (Change, error)
	// Changes: the versions ids name (as Change takes them), each once,
	// in the order asked, as Change reads each (Files filled, a merge's
	// against each parent, each file once; moves as ask says), read
	// together (git: one log of them all): a page's every version at
	// once. An id the store doesn't know is skipped, no error and no
	// Change for it: whoever reads a version's files from it takes "none
	// handed out" for "not known", never for "no files". A failed read is
	// an error (what was handed out before it is dropped, as a walk's).
	Changes(ctx context.Context, ids []Version, ask ChangesAsk, see func(Change) bool) error
	// TextAt: the file rel as v has it, its line ends "\n".
	TextAt(ctx context.Context, v Version, rel string) (string, error)
	// TextsAt: the text of each file of ask, as TextAt gives it, read
	// together (git: one cat-file of them all), handed to see in the
	// order asked, i its place in ask: each with its own error (as
	// TextAt's), never an empty text for one not read. An error where the
	// store itself failed: the files not handed to see by then are not
	// read, and none of them is "not there". nil only where every file
	// was handed out, or see said stop (false).
	TextsAt(ctx context.Context, ask []At, see func(i int, text string, err error) bool) error
	// OpenAt: the file rel as v has it, byte for byte.
	OpenAt(ctx context.Context, v Version, rel string) (io.ReadCloser, error)
	// CopyAt: the file rel as v has it, byte for byte, written into w as
	// it is read (never held whole: an undo's upload, Write.Body); w's
	// error as it is.
	CopyAt(ctx context.Context, v Version, rel string, w io.Writer) error
	// SizeAt: the bytes of the file rel as v has it, none of them read.
	SizeAt(ctx context.Context, v Version, rel string) (int64, error)
	// SameAt: the file rel on hand now holds the bytes v has it with
	// (git: the blob ids are equal), told without holding either; an
	// error where it can't tell (the file unreadable, git failing), never
	// "the same", nor "not". rel must have been checked by Files.Stat
	// first (git hash-object follows a link at rel).
	SameAt(ctx context.Context, v Version, rel string) (bool, error)
	// Diff: a unified diff, as git writes one; "" for no difference.
	// The lines it says gone and come are alike in every store, its file
	// headers not (the SQLite store's carry no index or mode line), nor,
	// in a hunk, where an ambiguous run of changed lines sits (git's
	// indent heuristic may move it: textdiff's doc).
	Diff(ctx context.Context, ask DiffAsk) (string, error)
	// Deleted: the removals and moves away ask picks, newest first, the
	// names that are back now among them.
	Deleted(ctx context.Context, ask DeletedAsk, see func(Removal) bool) error
	// Unversioned: the files ask picks that are not as the newest version
	// has them; never an empty list for a failure.
	Unversioned(ctx context.Context, ask UnversionedAsk) ([]Unversioned, error)
	// VersionForm: v is written as the store names its versions, or as
	// the short form it shows them in (ShortVersion; git: 7 to 64
	// lowercase hex digits, the SQLite store: a decimal number from 1).
	// Of the form alone, nothing looked up: such a v the store doesn't
	// have is still ErrNoVersion to every other method. Asked through
	// the function VersionForm.
	VersionForm(v string) bool
}

// versionFormMax: the longest version any store names (git's SHA-256
// id, 64 hex digits).
const versionFormMax = 64

// VersionForm: v, a version a request, a tool's argument or a file hands
// in, is one h could name (History.VersionForm), and is in any case
// short and made of ASCII letters and digits only, so nothing else (an
// option, a range, a ref's syntax, a second line) is ever taken for one,
// whatever a store's form says. Asked before v reaches h; whether h has
// such a version, its ErrNoVersion says.
func VersionForm(h History, v string) bool {
	return versionText(v) && h.VersionForm(v)
}

// versionText: v is short and made of ASCII letters and digits only
// (VersionForm, before any store is asked).
func versionText(v string) bool {
	if v == "" || len(v) > versionFormMax {
		return false
	}
	for _, c := range []byte(v) {
		if (c < '0' || c > '9') && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
			return false
		}
	}
	return true
}

// UntrackedOf: those of rels (files on hand) that h never took in: not in
// its newest version and not added for the next (git: not in its
// index; a file added with git add -N is taken in); a file its history
// leaves out (git: an ignored one) among
// them. An error, and none, where the history couldn't say, never
// "untracked".
func UntrackedOf(ctx context.Context, h History, rels []string) ([]string, error) {
	head, err := h.Head(ctx)
	if err != nil {
		return nil, err
	}
	var untracked []string
	for _, rel := range rels {
		un, err := h.Unversioned(ctx, UnversionedAsk{Rel: rel})
		if err != nil {
			return nil, err
		}
		held, err := heldBy(ctx, h, head, rel)
		if err != nil {
			return nil, err
		}
		// Untracked only where the history names no other way: a file
		// added (git add -N, or a conflict's "added by them") is taken in.
		if !held && !slices.ContainsFunc(un, func(u Unversioned) bool { return u.Rel == rel && u.How != Untracked }) {
			untracked = append(untracked, rel)
		}
	}
	return untracked, nil
}

// heldBy: the version head ("" none) holds the file rel; an error where
// h couldn't say.
func heldBy(ctx context.Context, h History, head Version, rel string) (bool, error) {
	if head == "" {
		return false, nil
	}
	switch _, err := h.SizeAt(ctx, head, rel); {
	case err == nil:
		return true, nil
	case errors.Is(err, ErrNotExist):
		return false, nil
	default:
		return false, err
	}
}

// Short: v as a person is shown it (ShortVersion).
func (v Version) Short() string { return ShortVersion(v) }

// ShortVersion: v as a person is shown it and may type it back: a git
// commit's id (40 or 64 hex digits) its first 7, any other as it is.
func ShortVersion(v Version) string {
	s := string(v)
	if (len(s) == 40 || len(s) == 64) && strings.Trim(s, "0123456789abcdef") == "" {
		return s[:7]
	}
	return s
}

// LogAll: which versions of the whole wiki, kept in one store or several,
// a merged log hands out (the router's LogAll): each store's Log asked
// with In, Fold, Author, Since, Files, Moves (as LogAsk has them), the
// stores' versions merged newest first by Change.At, ties by store key
// then id, each store's own order kept. No Rel, Upto, Before or After:
// those name one store's versions.
type LogAll struct {
	In     Scope
	Fold   bool
	Author string
	Since  time.Time
	Files  bool
	Moves  bool
	Max    int // 0: all
	// Cursor: go on after this version of the merged log (the last one a
	// page of it showed); the zero Cursor: from the newest.
	Cursor Cursor
}

// Cursor: a place in a merged log, the version there and its time.
type Cursor struct {
	At      time.Time
	Version VersionAt
}
