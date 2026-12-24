package taskfiles

import (
	"errors"
	"testing"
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
