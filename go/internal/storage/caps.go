// What a store can do beyond Store (the storage design's section 6): the
// capabilities it says it has (Caps), and the optional pieces a store, or
// its git side, may have: a remote its history is pointed at (Remote),
// work at a start and in the background (Upkeep), its own grep (Grepper),
// a space deleted for good (SpaceEraser).
// Each is reached by its XOf here, never by a type assertion above the
// store (TestOptionalStorePiecesAreAskedInStorage).

package storage

import "context"

// Caps: what a store can do beyond Store, asked once when the wiki's
// config is read and kept on it, so a view knows what to show before it
// asks the store. The git store's are git's: History, Remote and Transfer
// where git is on the PATH; Upkeep always.
type Caps struct {
	History  bool // versions are kept: the log, diffs, the deleted, undo, the uncommitted list
	Remote   bool // the history can be pointed at a remote (the setting git-remote: Remote)
	Transfer bool // a repository can be imported and exported (the transfer commands)
	Upkeep   bool // the store has work at a start and in the background (Upkeep)
}

// Remote: a store whose history can be pointed at a remote (the setting
// git-remote): Point points it at url, at the start and when the setting
// changes. Zonewiki itself never pushes or pulls; that is the host's.
type Remote interface {
	Point(ctx context.Context, url string) error
}

// Warning: what a store's start found and the log says; the wiki starts
// all the same.
type Warning string

// Upkeep: a store's own work at a start and in the background (the git
// store: its repository's checks, setup and packing). Check: what refuses
// the start before anything is written (a folder the store can't take);
// AtStart: the start's work, its error ending the start; Soon: work to do
// when the wiki is idle (a pack); Busy: that work runs now, so the
// process doesn't exit under it.
type Upkeep interface {
	Check(ctx context.Context) error
	AtStart(ctx context.Context) ([]Warning, error)
	Soon()
	Busy() bool
}

// SpaceEraser: a store that keeps the wiki whole, so a space deleted for
// good is rows of it and no folder (the SQLite store). EraseSpace: its
// rows. ClearErased: what the rows deleted before it held is in none of
// the store's files any more, and that is synced; an error, ErrBusy where
// it may be asked again, wherever it isn't so.
type SpaceEraser interface {
	EraseSpace(ctx context.Context, e SpaceErasure) error
	ClearErased(ctx context.Context) error
}

// SpaceErasure: a space to be deleted for good (SpaceEraser.EraseSpace):
// what lies at Key now, and every version's changes there. Head: the
// newest version when the deletion was begun ("": none); where a later one
// changed something at Key, or Head is none of the store's, it is refused;
// a draft put there since has no version, isn't told and goes.
// Said: the message, not empty, of the versions that keep another space's
// changes.
//
// All of it goes or nothing. Another space's rows stay as they were, but
// for what they say of the erased one: a page moved into it reads as
// removed, one moved out of it as added; and a version that lost or
// changed a row and keeps others has the message Said, as its own may tell
// of the erased space to who couldn't read it before. A version left
// without a change is kept without author, email and message, and Log
// leaves it out. Erased again, it finds nothing to do.
type SpaceErasure struct {
	Key  StoreKey
	Head Version
	Said string
}

// SpaceEraserOf: st's own deletion of a space, if it keeps the wiki whole.
func SpaceEraserOf(st any) (SpaceEraser, bool) {
	e, ok := st.(SpaceEraser)
	return e, ok
}

// GrepperOf: st's own grep, if it has one; GrepTexts greps one without.
func GrepperOf(st any) (Grepper, bool) {
	g, ok := st.(Grepper)
	return g, ok
}

// RemoteOf: st's remote, if its history can be pointed at one.
func RemoteOf(st any) (Remote, bool) {
	r, ok := st.(Remote)
	return r, ok
}

// UpkeepOf: st's own upkeep, if it has work at a start or in the
// background.
func UpkeepOf(st any) (Upkeep, bool) {
	u, ok := st.(Upkeep)
	return u, ok
}
