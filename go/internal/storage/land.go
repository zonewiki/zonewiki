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
)

// The errors Land answers with, beside a store's own, each tested with
// errors.Is. Each says nothing was written.
var (
	// ErrChanged: an Expect did not hold when the store looked, under its
	// own lock or in its transaction: read again and decide again.
	ErrChanged = errors.New("changed since it was read")
	// ErrBusy: refused for now (a lock, a timeout): the same Landing may
	// be handed in again.
	ErrBusy = errors.New("the store is busy")
	// ErrBadName: a Write's Rel or From, or an Expect's Rel, that the
	// name rules refuse.
	ErrBadName = errors.New("a name the store's rules refuse")
	// ErrTakeBack: a write failed and so did the taking back of those
	// placed before it: what is left stays, without a version, and
	// Landed.Written names it (a store that places files one by one: the
	// git store). Unlike the others it says something was written.
	ErrTakeBack = errors.New("a failed write could not be taken back")
)

// Landing: what one Land puts in place: its writes in the order given,
// the stamps they rest on, and as a version of who with what message, or
// as a draft.
type Landing struct {
	User    string // who lands it: the version's author, a draft's writer
	Message string
	Quiet   bool    // nobody is told of it (Landed.Tells false)
	Writes  []Write // placed in the order given; all or none, but for the MayFail ones
	Expect  []Expect
	Draft   bool // put in place, no version made; User kept as the writer of each
	// Placed: called once the writes are in place or taken back, before
	// the store makes the version, under its lock (the task files' view
	// given back, B6.3b); nil: nothing.
	Placed func()
}

// Write: one rel's new text, its removal (Text nil, From ""), or its move
// from From (Text nil: the bytes as they were; else its new text).
type Write struct {
	Rel     string
	Text    *string
	From    string
	MayFail bool // its failure is reported in Landed.Failed, the rest goes on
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
	// Land that is no draft, Version "".
	Landed func(Landing, Landed)
	// Step: a test's stop of a Land at sync or commit (a store with such
	// steps: the git store), the Landing failing with its error; nil:
	// none.
	Step func(Step, Landing) error
}

// Lander: the one way what a store holds changes. err == nil: every write
// but the reported MayFail ones is in place, in one version unless Draft
// or nothing changed, and the hook has run. ErrChanged, ErrBusy,
// ErrBadName, or the store's own error naming the write that failed:
// nothing of the Landing is in place. Any other error (ErrTakeBack, a
// version the git store couldn't make): no version, and Landed.Written
// names what is in place all the same, uncommitted, User's drafts.
type Lander interface {
	Land(ctx context.Context, l Landing) (Landed, error)
}

// Store: a store of the wiki: its pages, Land, and what it holds whole.
// Files, History and the rest join it with their pieces (the storage
// design's section 8).
type Store interface {
	Pages
	Lander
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
