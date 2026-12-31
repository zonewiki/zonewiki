package taskfiles

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// madeInPartErr: a landing across stores that stopped after its first part,
// the next refused with err (as pagefiles.MadeInPart says it).
type madeInPartErr struct{ err error }

func (e madeInPartErr) Error() string { return "made in part: " + e.err.Error() }
func (e madeInPartErr) Unwrap() error { return e.err }
func (e madeInPartErr) Written() bool { return true }
func (e madeInPartErr) InPart() bool  { return true }

const madeInPartShared = "main/_tasks/tasks.json"

// madeInPartStops: each landing of f from here on writes alice's files alone,
// then stops for cause; how many there were.
func madeInPartStops(f *fixture, cause error) *int {
	land, landings := f.Land, new(int)
	f.Land = func(user string, message commitwords.Subject, in PartWords, tasks Touches, l storage.Landing) (storage.Landed, error) {
		*landings++
		l.Writes = slices.DeleteFunc(slices.Clone(l.Writes), func(w storage.Write) bool { return !strings.HasPrefix(w.Rel, "~/alice/home/") })
		d, err := land(user, message, in, tasks, l)
		if err != nil {
			return d, err
		}
		return storage.Landed{Written: d.Written, Version: "v1"}, madeInPartErr{cause}
	}
	return landings
}

// A write that moves x from the shared file to alice's, whose landing across
// stores stopped after alice's file, is never answered saved, whatever
// stopped it, a first part without a version too: x is in both, and both are
// read. Nothing more is landed after the stop.
func TestMadeInPartWriteAcrossStoresIsNeverSaved(t *testing.T) {
	for _, cause := range []error{storage.ErrChanged, storage.ErrNotCommitted, storage.ErrUnsure, errors.New("no space left on device")} {
		f := newStore(t, "alice")
		f.write(t, "alice", []*Task{task("x", taskmodel.SharedOwner(), "")}, nil, "Make")
		landings := madeInPartStops(f, cause)
		err := durableMovesWrite(f, []*Task{task("x", taskmodel.UserOwner("alice"), "")}, nil)
		if !errors.Is(err, ErrInBoth) || errors.Is(err, storage.ErrNotCommitted) || *landings != 1 {
			t.Errorf("%v: answered %v after %d landings, want %v after one", cause, err, *landings, ErrInBoth)
		}
		if got := f.ids(t, madeInPartShared); !slices.Equal(got, []string{"x"}) {
			t.Errorf("%v: the shared file holds %v, want x's old copy", cause, got)
		}
	}
}

// A write of two owners' tasks that stopped between their files says that the
// change is to be made again, whatever stopped it, never that a task is in
// two places and its old copy to be deleted: each has one copy. So where it
// files a new task beside; a task moved beside is in both.
func TestMadeInPartWithNoTaskMovedSaysMakeItAgain(t *testing.T) {
	shared, alice := taskmodel.SharedOwner(), taskmodel.UserOwner("alice")
	named := func(id string, owner Owner) *Task {
		x := task(id, owner, "")
		x.Title = "Changed"
		return x
	}
	for name, c := range map[string]struct {
		beside []*Task
		inBoth bool
	}{
		"edits":      {beside: []*Task{task("z", shared, "")}},
		"a new task": {beside: []*Task{task("z", shared, ""), task("new", alice, "")}},
		"a move":     {beside: []*Task{task("z", alice, "")}, inBoth: true},
	} {
		for _, cause := range []error{storage.ErrChanged, storage.ErrNotCommitted, errors.New("no space left on device")} {
			f := newStore(t, "alice")
			f.write(t, "alice", []*Task{task("x", shared, ""), task("y", alice, ""), task("z", shared, "")}, nil, "Make")
			landings := madeInPartStops(f, cause)
			err := durableMovesWrite(f, append([]*Task{named("x", shared), named("y", alice)}, c.beside...), nil)
			if errors.Is(err, ErrInBoth) != c.inBoth || errors.Is(err, storage.ErrNotCommitted) || *landings != 1 {
				t.Errorf("%s, %v: answered %v after %d landings, want in both %t after one", name, cause, err, *landings, c.inBoth)
			}
			if _, refused := refusal.RefusalOf(err); !refused || !c.inBoth && err.Error() != string(msgTasksChangedInPart) {
				t.Errorf("%s, %v: answered %v, want %q", name, cause, err, msgTasksChangedInPart)
			}
		}
	}
}
