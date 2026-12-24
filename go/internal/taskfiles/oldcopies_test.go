package taskfiles

import (
	"errors"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/taskmodel"
)

// oldCopies: main's file with a and x, x's old copy hidden by an open move to
// the space dev; m is what the move says beside that.
func oldCopies(t *testing.T, m OpenMove) *fixture {
	t.Helper()
	f := newStore(t, "alice")
	f.put(t, "main/_tasks/tasks.json", `[{"id":"a","title":"A"},{"id":"x","title":"X"}]`)
	m.ID, m.Placed, m.Open, m.Moved = "s1", []string{"dev/_tasks/tasks.json"}, []string{"main/_tasks/tasks.json"}, []string{"x"}
	f.OpenMoves = func() ([]OpenMove, error) { return []OpenMove{m}, nil }
	return f
}

// The files of an owner whose hidden old copy the plan leaves out are only
// refiled; not where the open moves can't be told, though the last told are
// known.
func TestOldCopiesRefiledOnly(t *testing.T) {
	f := oldCopies(t, OpenMove{})
	shared := taskmodel.SharedOwner()
	files := []planned{{path: openIn(f.Dir(shared)), owner: shared, tasks: []*Task{{ID: "a", Title: "A"}}}}
	if !f.refiledOnly(shared, files) {
		t.Error("the hidden copy counts as a change")
	}
	f.OpenMoves = func() ([]OpenMove, error) { return nil, errors.New("not told") }
	if f.refiledOnly(shared, files) {
		t.Error("only refiled, though the open moves can't be told")
	}
}

// Dev can't be read: a write drops the copy a start found the new one of, and
// is refused where none did. A view the write holds is free while the copy is
// committed (CatchUp).
func TestOldCopiesDropped(t *testing.T) {
	for name, m := range map[string]OpenMove{"found": {}, "not settled": {Unsettled: []string{"x"}}} {
		t.Run(name, func(t *testing.T) {
			f := oldCopies(t, m)
			f.put(t, "dev/_tasks/tasks.json", "not a task list")
			asked := false
			f.CatchUp = func([]string) error {
				if asked = f.view.TryRLock(); asked {
					f.view.RUnlock()
				} else {
					t.Error("the view is held while the copy is committed")
				}
				return nil
			}
			f.Lock()
			defer f.Unlock()
			f.Hold()
			err := f.WriteOpenLocked(asker.User("alice"), []*Task{{ID: "a", Title: "Changed", Owner: taskmodel.SharedOwner()}}, "Edit")
			if want := name == "found"; (err == nil) != want || asked != want || err != nil && !errors.Is(err, ErrCorrupt) {
				t.Errorf("the write: %v, asked to commit %v; want it made %v", err, asked, want)
			}
		})
	}
}
