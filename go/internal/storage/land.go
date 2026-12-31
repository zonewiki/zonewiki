// Land: the one way what a store holds changes (Lander), what it is handed
// (Landing: its writes, the stamps they rest on, a draft or a version) and
// what it answers (Landed, the errors ErrChanged, ErrBusy, ErrBadName);
// and Store, a store with its pages, Land, Size and Taken. All or none:
// a Landing is in place whole or not at all, but for its writes marked
// MayFail (decision 9 of the storage design).

package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
)

// The errors Land answers with, beside a store's own, each tested with
// errors.Is. ErrChanged, ErrBusy and ErrBadName say nothing was written;
// ErrNotCommitted (and ErrTakeBack, which is one) says something was.
var (
	// ErrChanged: an Expect did not hold when the store looked, under its
	// own lock or in its transaction. The caller reads again and decides
	// again.
	ErrChanged = errors.New("changed since it was read")
	// ErrBusy: refused for now (a lock, a timeout). The caller may hand
	// the same Landing in again, but never one whose error is also
	// ErrNotCommitted: that one placed its writes (an ErrBusy after
	// placing), and ErrNotCommitted wins.
	ErrBusy = errors.New("the store is busy")
	// ErrBadName: a Write's Rel or From, or an Expect's Rel, that the
	// name rules refuse, or a path the Writes name twice (NamedTwice).
	// The caller tells its user the name is refused.
	ErrBadName = errors.New("a name the store's rules refuse")
	// ErrAcrossStores: a Landing whose rels (its Writes' Rel and From,
	// its Expects', its Also) lie in more than one of the stores a wiki
	// is kept in (one per space's folder): refused whole, by the router
	// before any store is asked, never landed in part. The caller tells
	// its user the change reaches parts that are kept apart.
	ErrAcrossStores = errors.New("a change that reaches more than one store")
	// ErrNotCommitted: the writes are in place, but no version was made
	// (the git store: its folders' sync, git, a step's stop failed after
	// placing). Landed.Written names them; they are User's drafts, which
	// a later version takes. The caller keeps what rests on them (never
	// undoing the write as if nothing was written) and tells its user the
	// change is written but not committed.
	ErrNotCommitted = errors.New("no version made")
	// ErrTakeBack: a write failed and so did the taking back of those
	// placed before it (a store that places files one by one: the git
	// store), or one of them was edited by hand since and is left so:
	// what is left stays, as with ErrNotCommitted, which every
	// ErrTakeBack also is; Landed.Written names only the rels left
	// changed (never none: a take-back that fails but leaves each
	// rel as it was is the write's own error), so the Landing is in
	// place in part. The caller does as for
	// ErrNotCommitted and tells its user the change is in part written.
	ErrTakeBack = errors.New("a failed write could not be taken back")
	// ErrPutBack: the writes were placed, but as their commit came to them
	// the files no longer lay as placed (another git's reset, an edit by
	// hand; one beside them that can't be looked at counts with them, alone
	// it is an ErrUnsure): nothing is committed, or a commit
	// without all of them, and the text may be in no file. It is also an
	// ErrChanged where none of the writes lies there still and no commit was
	// made (nothing of it is written: read again, decide again), else an
	// ErrTakeBack, Landed.Written naming those that do or can't be looked
	// at, or all where a commit was made and none does: an edit by hand may
	// hold their text. The caller never says "written".
	ErrPutBack = errors.New("its files don't lie as it put them")
	// ErrUnsure: beside ErrNotCommitted, why no version was made: the writes
	// were placed, but it isn't known that their files are there for good: the
	// sync before the commit failed, so a power cut may take them, or one
	// couldn't be looked at then (a disk's error); none was seen changed
	// (ErrPutBack, which wins). Which of the two its text alone says. The
	// caller says "written but not committed", and takes away no old copy
	// whose new one is among them.
	ErrUnsure = errors.New("its files aren't known to be there for good")
	// ErrSequencePending: a space's deletion refused, nothing written, as a
	// change across stores that touches it, or may, is landing now.
	ErrSequencePending = errors.New("a change across stores that touches it is landing now")
	// ErrSequenceUnread: a write refused, nothing written, as a record in
	// .zone/sequences can't be read: it may be a space's deletion, so none is
	// never assumed. No start mends
	// that: the caller tells its user that an admin must look at it.
	ErrSequenceUnread = errors.New("the records of spaces being deleted can't all be read")
	// ErrSpaceErasing: a write refused, nothing written, as a store it
	// lies in is a space's being deleted for good: doing it again never
	// helps.
	ErrSpaceErasing = errors.New("a space it writes in is being deleted for good")
	// ErrStoreAway: a write refused, nothing written, as a store it lies in
	// can't be written to now: its space has none yet, or it is closed.
	ErrStoreAway = errors.New("a store it writes in isn't there to write to now")
)

// MarkedError: a write refused, nothing written, as git takes nothing of Rel:
// it was told not to look at it (git update-index --assume-unchanged,
// --skip-worktree) and the write takes it away, or goes over it unseen
// (Landing.Restores), or it holds nothing of it (Untracked) and the write goes
// over it unseen: no version would hold what is lost.
type MarkedError struct {
	Rel string
	// Untracked: no mark: git holds nothing of Rel, which a .gitignore names or
	// which lies in a git repository of its own.
	Untracked bool
}

// Error: the file, and how its mark is taken off.
func (e *MarkedError) Error() string {
	if e.Untracked {
		return "git keeps nothing of " + e.Rel + " (a .gitignore names it, or it lies in a git repository of its own)"
	}
	return "git was told not to look at " + e.Rel + ", so it takes no change of it (git update-index --no-assume-unchanged FILE, or --no-skip-worktree FILE, takes the mark off)"
}

// Landing: what one Land puts in place: its writes in the order given,
// the stamps they rest on, and as a version of who with what message, or
// as a draft.
type Landing struct {
	User string // who lands it: the version's author, a draft's writer
	// Email: the version's author's address, as History's Change.Email
	// gives it back (the store's history.AuthorEmail(User), a visitor's
	// anonymous's); "" for Zonewiki itself and a landing by hand. The git
	// store takes its author from its own Options.Author and ignores it.
	Email   string
	Message string
	Quiet   bool    // nobody is told of it (Landed.Tells false)
	Writes  []Write // placed in the order given; all or none, but for the MayFail ones
	Expect  []Expect
	Draft   bool // put in place, no version made; User kept as the writer of each
	// Also: rels already in place, uncommitted (text left by a draft or
	// written by hand, files written above the store), taken into the
	// version with the writes, as they are; never taken back. A rel with
	// nothing unversioned adds nothing (no version where nothing else
	// changed, no error). Never with Draft.
	Also []string
	// Restores: its texts are older ones brought back (an undo, a restore),
	// or go over one that a conflict's answer replaces (Keep mine) or puts
	// back after (an edit set aside), or that a save or an assistant's
	// overwrite without its hash replaces, or is an upload over a file, so
	// who lands it needn't have seen what they replace: refused (MarkedError)
	// where one goes over a file that is there and git takes nothing of (told not to look at it, or holding
	// nothing of it, so whoever lands it commits first what isn't in a
	// version). A store without git asks nothing.
	Restores bool
	// Keep: it keeps a text in the history for a write after it, which
	// writes over that text: Land answers only once the version is on disk
	// with all before it, and an error says that isn't known: the caller
	// writes nothing then. For no other landing: it costs the git store a
	// sync of its whole repository. Without it a landing with Also is
	// synced so by the first landing with Writes after it, before they are
	// placed.
	Keep bool
	// Placing: called by each Land at most once, under its lock, once
	// nothing more can refuse it but its writes' placing (the git store:
	// after the Expects, which are looked at again after it, as it may
	// wait, before the first write is placed; the SQLite
	// store: after its inserts, before its COMMIT); the func it returns
	// (placed, if not nil) is called exactly once after it: the git store
	// once the writes are placed or taken back, before its folders are
	// synced and the version made; the SQLite store once its COMMIT has
	// returned, or failed. A Landing refused before (a bad name, an Expect,
	// ErrBusy before its inserts) calls neither. The task files' view
	// (B6.3): readers kept out while the writes go in, so none sees a
	// task in no file. Nil: nothing.
	Placing func() (placed func())
}

// Write: one rel's new text, its new bytes (Body), its removal (Text
// and Body nil, From ""), or its move from From (Text nil: the bytes as
// they were; else its new text).
type Write struct {
	Rel  string
	Text *string
	// Body: the rel's new bytes, written into w by the store, Size of
	// them: called once by each try of a Land (a Landing handed in again
	// after ErrBusy calls it again, so it opens its source each time and
	// closes what it opened), before the git store's lock or inside the
	// SQLite store's transaction. Never with Text, From or Draft; nil:
	// none (WriteBody).
	Body    func(w io.Writer) error
	Size    int64 // Body's bytes: other than Size refuses the Landing
	From    string
	MayFail bool // its failure is reported in Landed.Failed, the rest goes on
	// Seen: Text was made from the file at Rel as its Expect has it, and keeps
	// what it held but for the change (a task file's): a Landing that Restores
	// puts it also over a file git holds nothing of, though not over a marked
	// one, which no commit takes.
	Seen bool
	// Durable: a barrier: this write and every write before it are on
	// disk, bytes and folder entries, before any write after it is
	// placed (a task in its new file before it leaves its old one).
	// The barriers cut Writes into segments: a rel may be named once in
	// each (NamedTwice), and the take-back of a Landing with a barrier
	// stops at its first put-back that fails, the put-backs made durable
	// before it crosses a barrier backwards, so what a stop leaves is
	// what the writes' order allowed. A store that lands in one
	// transaction asks nothing more of it.
	Durable bool
}

// ErrBodySize: a Body wrote other than its Write's Size bytes (its source
// changed while it was read): the Landing is refused, nothing written.
var ErrBodySize = errors.New("the file changed while it was read")

// Puts: w puts bytes at Rel (a Text or a Body), rather than removing or
// moving.
func (w Write) Puts() bool { return w.Text != nil || w.Body != nil }

// Removes: w takes Rel away (no Text, no Body, no From). A removal may
// name any clean rel (CleanRel) with no link on the way to it, also one
// the name rules refuse (a hand file in a "_" folder) and a link at its
// last part, which is taken away, not followed; reading and writing such
// a rel stay refused (settled point 2 of the B6.2 design).
func (w Write) Removes() bool { return !w.Puts() && w.From == "" }

// BodyRule: nil where w's Body, if any, is one a store takes: not with a
// Text, a From or a negative Size, and not in a draft; and no Size without
// a Body (a Body nil by mistake is never read as a removal).
func BodyRule(w Write, draft bool) error {
	switch {
	case w.Body == nil && w.Size != 0:
		return fmt.Errorf("%q: %d bytes but no body to write them", w.Rel, w.Size)
	case w.Body == nil:
		return nil
	case w.Text != nil:
		return fmt.Errorf("%q: a write with both a text and a body", w.Rel)
	case w.From != "":
		return fmt.Errorf("%q: a move with a body", w.Rel)
	case w.Size < 0:
		return fmt.Errorf("%q: a body of %d bytes", w.Rel, w.Size)
	case draft:
		return fmt.Errorf("%q: a draft with a body", w.Rel)
	}
	return nil
}

// WriteBody: w's Body written into to, its bytes counted: ErrBodySize
// where it writes other than w.Size (more refused as they come, so a
// grown source never writes past Size), else Body's error.
func WriteBody(w Write, to io.Writer) error {
	c := &bodyCounter{to: to, left: w.Size}
	err := w.Body(c)
	switch {
	case c.over:
		return fmt.Errorf("more than its %d bytes: %w", w.Size, ErrBodySize)
	case err != nil:
		return err
	case c.left != 0:
		return fmt.Errorf("%d bytes of its %d: %w", w.Size-c.left, w.Size, ErrBodySize)
	}
	return nil
}

// bodyCounter: the writer WriteBody hands a Body: the bytes left of its
// Size, refusing more.
type bodyCounter struct {
	to   io.Writer
	left int64
	over bool
}

func (c *bodyCounter) Write(b []byte) (int, error) {
	if int64(len(b)) > c.left {
		c.over = true
		return 0, ErrBodySize
	}
	n, err := c.to.Write(b)
	c.left -= int64(n)
	return n, err
}

// NamedTwice: ErrBadName where ws name one path twice in one segment
// (the writes up to and with a Durable one, then the next up to the next
// Durable one, and so on), as the Rel or the From of any write (a move
// onto its own source among them); nil where each path is named once in
// each segment. Every store refuses such a Landing before anything is
// placed: a store that takes writes back one by one would take the
// second's back to what was there before the first. A path named in two
// segments is written twice (a task file that gains a task before the
// barrier and loses one after it): its Expect is what was there before
// the Landing, its take-back puts back what was there before its first
// write.
func NamedTwice(ws []Write) error {
	seen := map[string]bool{}
	for _, w := range ws {
		for _, rel := range []string{w.Rel, w.From} {
			if rel == "" {
				continue
			}
			if seen[rel] {
				return fmt.Errorf("%q is named by two of the writes: %w", rel, ErrBadName)
			}
			seen[rel] = true
		}
		if w.Durable {
			clear(seen)
		}
	}
	return nil
}

// LeadsThroughAWrite: ErrBadName where a write's Rel lies under the Rel
// of another write (a text, a body, a move's place, a removal: each names
// a file), in either order: a file never holds a folder, and a removal of
// a file and a write under its name are refused alike in every store.
// Every store refuses such a Landing before anything is placed, in the
// same words as a file under a file already there.
func LeadsThroughAWrite(ws []Write) error {
	files := map[string]bool{}
	for _, w := range ws {
		files[w.Rel] = true
	}
	for _, w := range ws {
		for i := range len(w.Rel) {
			if w.Rel[i] == '/' && files[w.Rel[:i]] {
				return fmt.Errorf("%q leads through a file, %q, written with it: %w", w.Rel, w.Rel[:i], ErrBadName)
			}
		}
	}
	return nil
}

// Expect: the stamp Rel was read at; the zero Stamp: Rel must not be
// there. One that doesn't hold refuses the whole Landing (ErrChanged).
type Expect struct {
	Rel string
	At  Stamp
}

// WriteErr: a MayFail write that failed, and why.
type WriteErr struct {
	Rel string
	Err error
}

// Landed: what a Land did.
type Landed struct {
	Version Version          // "" where no version was made: a draft, nothing changed
	Parent  Version          // the newest version before it; "" for the first
	Changed []string         // the rels the version changed, as the store found them: a write of the same bytes is none
	Tells   bool             // the hook may tell people: not Quiet
	At      map[string]Stamp // each rel written (put or moved to) and its new stamp
	Written []string         // the Writes' rels in place: all but Failed's on success; on an error none, but as Lander says
	Failed  []WriteErr       // the MayFail ones that failed
}

// Step: a named point of a Land, where a test or the fault matrix's build
// may stop it (Hooks.Step).
type Step string

// The steps, in their order.
const (
	StepWrite  Step = "write"  // before each file is put in place (the fault point's alone)
	StepSync   Step = "sync"   // in place, folders not yet synced
	StepCommit Step = "commit" // synced, the version not yet made
	StepTell   Step = "tell"   // the version made, the hook not yet run
)

// Hooks: handed to a store when it is opened.
type Hooks struct {
	// Landed: after each version, in the versions' order, before the
	// next Land may begin (so it may not Land itself); nil: none (a
	// test's store). A store that keeps no history calls it after each
	// Land that is no draft, Version ""; so does the git store for a
	// version git made but didn't name.
	Landed func(Landing, Landed)
	// Step: a test's stop of a Land at sync or commit (a store with such
	// steps: the git store), the Landing failing with its error; nil:
	// none.
	Step func(Step, Landing) error
}

// Lander: the one way what a store holds changes. err == nil: every write
// but the reported MayFail ones is in place, in one version unless Draft
// or nothing changed, and the hook
// has run. ErrNotCommitted (ErrTakeBack
// among them): no version, and Landed.Written names what is in place all
// the same, uncommitted, User's drafts. Any other error (ErrChanged,
// ErrBusy, ErrBadName, or the store's own, naming the write that failed
// or what it couldn't look at): nothing of the Landing is in place.
type Lander interface {
	Land(ctx context.Context, l Landing) (Landed, error)
}

// Store: a store of the wiki: its pages, its files, Land, and what it
// holds whole, and its History. The rest join it with their pieces (the
// storage design's section 8).
type Store interface {
	Pages
	Lander
	History
	// Files: the store's files (a value of its own: its Stat and List
	// aren't the pages').
	Files() Files
	// Size: the bytes the content holds now (pages, uploads, task files,
	// other files; not the history, not .zone). An error where it can't be
	// told for all of it: never a smaller figure.
	Size(ctx context.Context) (int64, error)
	// Taken: something lies at rel or below it under a name that equals
	// rel's in any case (strings.EqualFold), each part compared so: a
	// file at rel, or a folder at rel holding anything. An error where it
	// can't be told, and for a rel that isn't clean (CleanRel): never
	// false then.
	Taken(ctx context.Context, rel string) (bool, error)
}
