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
	r := f.newRead(asker.User("alice"), []Owner{shared})
	files := []planned{{path: openIn(f.Dir(shared)), owner: shared, tasks: []*Task{{ID: "a", Title: "A"}}}}
	if !f.refiledOnly(asker.User("alice"), r, shared, files, false) {
		t.Error("the hidden copy counts as a change")
	}
	f.OpenMoves = func() ([]OpenMove, error) { return nil, errors.New("not told") }
	if f.refiledOnly(asker.User("alice"), r, shared, files, false) {
		t.Error("only refiled, though the open moves can't be told")
	}
}

// A task written back into main with its hidden old copy's very text is a
// change of main all the same: its right is asked, so who only reads main is
// refused as such, whether or not a start may still take the copy away.
func TestOldCopiesPutBackAsksTheRight(t *testing.T) {
	shared := taskmodel.SharedOwner()
	for _, pending := range [][]string{nil, {"main/_tasks/tasks.json"}} {
		f := oldCopies(t, OpenMove{Pending: pending})
		text, err := taskmodel.Encode([]*Task{{ID: "a", Title: "A"}, {ID: "x", Title: "X"}})
		if err != nil {
			t.Fatal(err)
		}
		f.put(t, "main/_tasks/tasks.json", text)
		f.GiveBack = func(string, []string, bool) error { return nil }
		reads := errors.New("only reads there")
		f.MayWrite = func(_ asker.Asker, owners ...Owner) error {
			if len(owners) > 0 {
				return reads
			}
			return nil
		}
		f.lockRead("alice")
		err = f.WriteOpenLocked(asker.User("alice"), []*Task{{ID: "a", Title: "A", Owner: shared}, {ID: "x", Title: "X", Owner: shared}}, "Move back")
		f.Unlock()
		if !errors.Is(err, reads) {
			t.Errorf("pending %v: %v, want it refused for its right", pending, err)
		}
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
			f.lockRead("alice")
			defer f.Unlock()
			f.Hold()
			err := f.WriteOpenLocked(asker.User("alice"), []*Task{{ID: "a", Title: "Changed", Owner: taskmodel.SharedOwner()}}, "Edit")
			if want := name == "found"; (err == nil) != want || asked != want || err != nil && !errors.Is(err, ErrCorrupt) {
				t.Errorf("the write: %v, asked to commit %v; want it made %v", err, asked, want)
			}
		})
	}
}
