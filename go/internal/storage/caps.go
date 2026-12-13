// What a store can do beyond Store (the storage design's section 6): the
// capabilities it says it has (Caps), and the optional pieces a store, or
// its git side, may have: its own merge (Merger), a remote its history is
// pointed at (Remote), work at a start and in the background (Upkeep),
// its own grep (Grepper). Each is reached by its XOf here, never by a
// type assertion above the store (TestOptionalStorePiecesAreAskedInStorage).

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

// Merger: a store that merges texts itself (git merge-file where git is
// there): the three-way merge of mine and theirs from base, with git's
// conflict markers where both changed a line (clean false), mine
// labelled yours and theirs theirName; an error where it failed or a text
// is binary. A store without one is merged by textmerge's Merge3, which
// merges as git does.
type Merger interface {
	Merge(ctx context.Context, mine, base, theirs, theirName string) (merged string, clean bool, err error)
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

// MergerOf: st's own merge, if it has one (a store, or a side of one).
func MergerOf(st any) (Merger, bool) {
	m, ok := st.(Merger)
	return m, ok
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
