// The one answer of every door to a change across stores that stopped for good
// after its first part (storage.StoppedError): what it moves is in both
// places, why, and what to do.

package taskfiles

import (
	"errors"
	"zonewiki/internal/refusal"
	"zonewiki/internal/said"
	"zonewiki/internal/storage"
)

// The kinds of an InBoth, for errors.Is: every one is ErrInBoth.
var (
	// ErrInBoth: a change across stores that stopped after its first part:
	// not saved as a whole, and not to be tried again, as what it moves is in
	// its new place and its old one both.
	ErrInBoth = errors.New("in both places")
	// ErrListPartly: a list's delete that stopped with the list still there.
	ErrListPartly = errors.New("the list isn't deleted, its tasks in both lists")
	// ErrListGone: a list's delete that stopped with the list gone from its
	// registry already.
	ErrListGone = errors.New("the list is gone, tasks of it in both places")
)

// inBoth: an InBoth: the refusal said, its kind and why.
type inBoth struct {
	said, kind error
	why        storage.LeftWhy
}

// Error: the words of the answer.
func (e *inBoth) Error() string { return e.said.Error() }

// Unwrap: the refusal, for refusal.RefusalOf. Never what stopped the change,
// which would be read as saved but not committed, or as nothing written.
func (e *inBoth) Unwrap() error { return e.said }

// Is: target is the answer's kind, or ErrInBoth.
func (e *inBoth) Is(target error) bool { return target == e.kind || target == ErrInBoth }

// InBoth: the answer of a page's, a folder's or a note's door whose change
// stopped for why: lead, what is in both places in the door's own words, then
// the reason and what to do. Only a copy known to be committed may be all that
// is left, so where the new one isn't, or may not be, that comes before
// deleting the old one.
func InBoth(kind error, lead said.Said, why storage.LeftWhy) error {
	return inBothOf(movedPages, kind, lead, why)
}

// movedWhat: what a change across stores moved, by which its new copy is
// committed in other ways.
type movedWhat int

const (
	movedPages movedWhat = iota
	movedTasks           // tasks, a deleted list's too
	movedList            // a list with its tasks
)

// inBothOf: InBoth, of what was moved.
func inBothOf(of movedWhat, kind error, lead said.Said, why storage.LeftWhy) error {
	both := &inBoth{kind: kind, why: why}
	switch {
	case why == storage.LeftUncommitted && of == movedTasks:
		both.said = refusal.RefuseAs(refusal.RefusedConflict, msgTasksUncommitted, lead.String())
	case why == storage.LeftUncommitted && of == movedList:
		both.said = refusal.RefuseAs(refusal.RefusedConflict, msgListUncommitted, lead.String())
	case why == storage.LeftUncommitted:
		both.said = refusal.RefuseAs(refusal.RefusedConflict, msgInBothUncommitted, lead.String())
	case why == storage.LeftNewChanged:
		both.said = refusal.RefuseAs(refusal.RefusedConflict, msgInBothNewChanged, lead.String())
	case why == storage.LeftOldChanged:
		both.said = refusal.RefuseAs(refusal.RefusedConflict, msgInBothOldChanged, lead.String())
	default:
		both.said = refusal.RefuseAs(refusal.RefusedConflict, msgInBothFailed, lead.String())
	}
	return both
}

// ListInBoth: err, an InBoth of tasks, as the one of kind of the list moved
// with them, that begins with lead; its reason stays.
func ListInBoth(kind error, lead said.Said, err error) error {
	b := (*inBoth)(nil)
	if !errors.As(err, &b) {
		return inBothOf(movedList, kind, lead, storage.LeftFailed)
	}
	return inBothOf(movedList, kind, lead, b.why)
}

// TasksInBoth: the InBoth of tasks moved, a landing's that stopped for why.
// It names no place: who reads it may see one of them alone.
func TasksInBoth(why storage.LeftWhy) error {
	return inBothOf(movedTasks, ErrInBoth, msgTasksInBoth.With(), why)
}
