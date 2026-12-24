// A file an operation writes (FileWrite), a write that failed part way
// (WriteError) and a file whose links couldn't follow (FileErr); the
// writes themselves are package content's pageops*.go and repointlinks.go.

package pagefiles

import (
	"errors"
	"path/filepath"
	"slices"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// FileWrite: a file an operation writes (content's landings): the text it is to
// hold, nil to take it away; mayFail: a link re-pointed on the way, whose
// failure doesn't stop the rest.
type FileWrite struct {
	Path    string
	Text    *string
	MayFail bool
}

// WriteError: a write that failed part way: its own commit failed, or one
// that had to come first (keepPending), or a rename's links couldn't all be
// re-pointed; msg says what that left. A 500 from a route, a tool error the
// assistant reads from an MCP tool (HandleMCP). written: the change itself
// is made, on disk, and what failed is only its commit (NotCommitted).
// nothing: it stopped before its first change (NothingWritten). As an
// error it says msg, then what failed.
type WriteError struct {
	msg     string
	err     error
	written bool
	nothing bool
}

func (e *WriteError) Error() string { return e.msg + ": " + e.err.Error() }

// Said: what the write left, without what failed (git's or a file's
// error, which may name a path on the server): what an assistant's tool
// error tells, the error itself logged.
func (e *WriteError) Said() string { return e.msg }

// Unwrap: what failed (git's error, a file's), for errors.Is and errors.As.
func (e *WriteError) Unwrap() error { return e.err }

// WriteFailed: a *WriteError that says msg, then err, what failed.
func WriteFailed(msg string, err error) error { return &WriteError{msg: msg, err: err} }

// NothingWritten: a *WriteError of a write that stopped before its first
// change (NothingChanged): it says that nothing was changed and why, then
// err, what failed.
func NothingWritten(why string, err error) error {
	return &WriteError{msg: "nothing was changed: " + why, err: err, nothing: true}
}

// NothingChanged: err is a write's that stopped before its first change
// (NothingWritten), not one that goes on from there (MadeInPart).
func NothingChanged(err error) bool {
	var we *WriteError
	return errors.As(err, &we) && we.nothing
}

// NotCommittedFirst: a NothingWritten of a write that stopped at the commit
// of what it commits first (what: another's draft, say, or a clause that
// ends in "which") with err; where that commit is made and only its sync
// failed (CommittedUnsynced), it says so. told is what it wraps: err, or
// words that name nothing err does.
func NotCommittedFirst(what string, err, told error) error {
	if CommittedUnsynced(err) {
		return NothingWritten(what+", committed first, could still be taken out of the history by a power cut", told)
	}
	return NothingWritten(what+" couldn't be committed first", told)
}

// NotCommitted: a write's own commit failed (GitCommit): the change is on
// disk, in the Uncommitted list, but not in the history. Where the commit
// is made and only its sync failed (storage.ErrCommitUnsynced) it says
// that, and of a joined error whose landings differ (LandingLeft) both.
func NotCommitted(err error) error {
	if err == nil {
		return nil
	}
	switch left := LandingLeftBy(err); {
	case left.Unsynced && left.NotCommitted:
		return &WriteError{msg: "the change is written, but part of it is not committed, and a power cut could still take the rest out of the history", err: err, written: true}
	case left.Unsynced:
		return &WriteError{msg: "the change is written and committed, but a power cut could still take it out of the history", err: err, written: true}
	}
	return &WriteError{msg: "the change is written but not committed", err: err, written: true}
}

// LandingLeft: what the landings that failed with an error left, each
// branch of a joined one read by itself (LandingLeftBy).
type LandingLeft struct {
	InPart       bool // taken back in part (storage.ErrTakeBack)
	NotCommitted bool // placed, its commit failed
	Unsynced     bool // committed, only the commit's sync failed (storage.ErrCommitUnsynced)
	NotMade      bool // a change not made (a WriteError not written)
}

// LandingLeftBy: the LandingLeft of err. storage.ErrCommitUnsynced, beside
// the ErrNotCommitted Land adds, is Unsynced alone; what a change not made
// wraps is its own, not read.
func LandingLeftBy(err error) LandingLeft {
	var left LandingLeft
	var walk func(err error)
	walk = func(err error) {
		we, isWrite := err.(*WriteError)
		switch {
		case err == nil:
			return
		case isWrite && !WrittenAnyway(we):
			left.NotMade = true
			return // nothing of it saved: what it wraps is its own (WriteError.Said)
		case err == storage.ErrTakeBack: // ==, not errors.Is: walk unwraps, and stops at a change not made
			left.InPart = true
		case madeUnsynced(err):
			left.Unsynced = true
			return
		case err == storage.ErrNotCommitted, isWrite && !errors.Is(err, storage.ErrCommitUnsynced):
			left.NotCommitted = true
		}
		switch u := err.(type) {
		case interface{ Unwrap() []error }:
			for _, e := range u.Unwrap() {
				walk(e)
			}
		case interface{ Unwrap() error }:
			walk(u.Unwrap())
		}
	}
	walk(err)
	return left
}

// madeUnsynced: err itself, not a branch of it, is a landing's whose
// commit is made and only its sync failed: storage.ErrCommitUnsynced, or
// what Land wraps it in beside storage.ErrNotCommitted.
func madeUnsynced(err error) bool {
	if err == storage.ErrCommitUnsynced {
		return true
	}
	u, ok := err.(interface{ Unwrap() []error })
	return ok && slices.Contains(u.Unwrap(), storage.ErrNotCommitted) && errors.Is(err, storage.ErrCommitUnsynced)
}

// CommittedUnsynced: all that err's landings left is commits whose sync
// failed: nothing of them is uncommitted.
func CommittedUnsynced(err error) bool {
	return LandingLeftBy(err) == LandingLeft{Unsynced: true}
}

// MadeInPart: a write of several places whose own change is made, and
// some of whose other places' were not saved (refused, nothing written
// there): msg says so, err what failed. WrittenAnyway, as the change
// itself is not to be undone, but never said as "not committed".
func MadeInPart(msg string, err error) error {
	if err == nil {
		return nil
	}
	return &WriteError{msg: msg, err: err, written: true}
}

// AcrossStores: err as the wiki refuses it where it is
// storage.ErrAcrossStores (a change whose files lie in two stores, each a
// space's: nothing written): a conflict whose message says so, its cause
// still storage.ErrAcrossStores to errors.Is, the stores' names not said;
// any other err as it is. The one message of that refusal, said by the
// store's Land.
func AcrossStores(err error) error {
	if !errors.Is(err, storage.ErrAcrossStores) {
		return err
	}
	return &storeRefusal{refusal.RefuseAs(refusal.RefusedConflict, msgAcrossStores), err}
}

// SpaceErasing: err as the wiki refuses it where it is
// storage.ErrSpaceErasing (a write in a store the open deletion of a space
// holds back: nothing written): a conflict whose message says so, its
// cause still storage.ErrSpaceErasing to errors.Is, the stores' names and
// the deletion's id not said; any other err as it is. Said by the store's
// Land and LandSequence.
func SpaceErasing(err error) error {
	if !errors.Is(err, storage.ErrSpaceErasing) {
		return err
	}
	return &storeRefusal{refusal.RefuseAs(refusal.RefusedConflict, msgSpaceErasing), err}
}

// SequenceUnread: err as the wiki refuses it where it is
// storage.ErrSequenceUnread (a write while the record of an unfinished
// change can't be read, so what it holds back can't be told: nothing
// written): a conflict whose message says so, its cause still
// storage.ErrSequenceUnread to errors.Is, the record's id and why not
// said (whoever refuses logs them); any other err as it is. Said by the
// store's Land and LandSequence.
func SequenceUnread(err error) error {
	if !errors.Is(err, storage.ErrSequenceUnread) {
		return err
	}
	return &storeRefusal{refusal.RefuseAs(refusal.RefusedConflict, msgSequenceUnread), err}
}

// StoreAway: err as the wiki refuses it where it is storage.ErrStoreAway
// (a write in a space whose store isn't made yet or is closed: nothing
// written): a conflict whose message says so, its cause still
// storage.ErrStoreAway to errors.Is, the store and why not said (whoever
// refuses logs them); any other err as it is. Said by the store's Land and
// LandSequence, and by the checks of a move across stores.
func StoreAway(err error) error {
	if !errors.Is(err, storage.ErrStoreAway) {
		return err
	}
	return &storeRefusal{refusal.RefuseAs(refusal.RefusedConflict, msgStoreAway), err}
}

// storeRefusal: AcrossStores', SpaceErasing's, StoreAway's and SequenceUnread's
// refusal: its words, and
// to errors.Is and errors.As both the refusal (refusal.RefusalOf finds
// it) and the store's error, whose words (the stores' names) it doesn't
// say.
type storeRefusal struct{ refused, cause error }

// Error: the refusal's text alone.
func (e *storeRefusal) Error() string { return e.refused.Error() }

// Unwrap: the refusal and the store's error.
func (e *storeRefusal) Unwrap() []error { return []error{e.refused, e.cause} }

// WrittenAnyway: err says a change that is made, with something left to
// do about it (its commit: NotCommitted), not one that wasn't made. What a
// write of several steps asks before it undoes the steps before: a step
// that is made is not undone for its commit.
func WrittenAnyway(err error) bool {
	var we *WriteError
	return errors.As(err, &we) && we.Written()
}

// Written: the change e says is made (WrittenAnyway), for a package
// below this one (taskfiles), which asks it of an error it can't name.
func (e *WriteError) Written() bool { return e.written }

// RelPath is posixpath.relpath(target, start) for slugs.
func RelPath(target, start string) string {
	if start == "" {
		start = "."
	}
	rel, err := filepath.Rel(start, target)
	if err != nil {
		return target
	}
	return filepath.ToSlash(rel)
}

// FileErr: what kept the links on one file (Path: absolute), a page or a
// task file, from being re-pointed or written: its place says whom
// linkErrors tells. As an error it says Err.
type FileErr struct {
	Path string
	Err  error
}

func (e *FileErr) Error() string { return e.Err.Error() }

// Unwrap: Err, for errors.Is and errors.As.
func (e *FileErr) Unwrap() error { return e.Err }
