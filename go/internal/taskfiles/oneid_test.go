package taskfiles

import (
	"errors"
	"slices"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// oneIDStore: the shared file with a and x, alice's with her own x.
func oneIDStore(t *testing.T) (f *fixture, moved *[]Moved) {
	t.Helper()
	f = newStore(t, "alice")
	f.put(t, "main/_tasks/tasks.json", `[{"id":"a","title":"A"},{"id":"x","title":"X"}]`)
	f.put(t, "~/alice/home/_tasks/tasks.json", `[{"id":"x","title":"X"}]`)
	moved = new([]Moved)
	f.Carry = func(m []Moved) ([]storage.Write, []storage.Expect, error) {
		*moved = append(*moved, m...)
		return nil, nil, nil
	}
	return f, moved
}

// Two owners' tasks of one id changed in one write are none moved: what is
// kept beside the one (its uploads) doesn't go to the other's space.
func TestTwoTasksOfOneIDChangedTogetherAreNotMoved(t *testing.T) {
	f, moved := oneIDStore(t)
	mine, theirs := task("x", taskmodel.UserOwner("alice"), ""), task("x", taskmodel.SharedOwner(), "")
	mine.Tags, theirs.Tags = []string{"t"}, []string{"t"}
	if err := durableMovesWrite(f, []*Task{task("a", taskmodel.SharedOwner(), ""), theirs, mine}, nil); err != nil {
		t.Fatal(err)
	}
	if len(*moved) != 0 {
		t.Errorf("moved: %+v", *moved)
	}
}

// A task filed where its owner to be has another of its id is refused,
// nothing written; but not where that other is an open move's old copy,
// hidden or shown again, which the task moved back takes the place of.
func TestATaskIsNotFiledBesideAnotherOfItsID(t *testing.T) {
	const main, own = "main/_tasks/tasks.json", "~/alice/home/_tasks/tasks.json"
	old := OpenMove{ID: "s1", Placed: []string{own}, Open: []string{main}}
	hidden, shown := old, old
	hidden.Moved, shown.Shown = []string{"x"}, []string{"x"}
	for name, c := range map[string]struct {
		moves []OpenMove
		twice bool // the old copy is read, so the write has both
		want  error
	}{"another": {nil, true, ErrIDTaken}, "an old copy": {[]OpenMove{hidden}, false, nil}, "an old copy shown": {[]OpenMove{shown}, true, nil}} {
		f, _ := oneIDStore(t)
		f.OpenMoves = func() ([]OpenMove, error) { return c.moves, nil }
		f.GiveBack = func(string, []string, bool) error { return nil }
		f.CloseMove = func(string) error { return nil }
		back := task("x", taskmodel.SharedOwner(), "")
		back.Title = "X moved back"
		tasks := []*Task{task("a", taskmodel.SharedOwner(), "")}
		if c.twice {
			tasks = append(tasks, task("x", taskmodel.SharedOwner(), ""))
		}
		if err := durableMovesWrite(f, append(tasks, back), nil); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		if held := f.ids(t, own); slices.Contains(held, "x") != (c.want != nil) {
			t.Errorf("%s: alice's file holds %v", name, held)
		}
	}
}

// A task that goes from one owner to another beside a third's changed one of
// its id came to the owner who had none; only where each had one (a stopped
// move's old copy, moved back onto) to one whose task changed.
func TestATaskMovedCameToWhoHadNone(t *testing.T) {
	inbox, garden, yard := taskmodel.UserOwner("alice"), taskmodel.SpaceOwner("garden"), taskmodel.SpaceOwner("yard")
	was, changed := &Task{ID: "x", Title: "X"}, &Task{ID: "x", Title: "X, changed"}
	for name, c := range map[string]struct {
		now  map[Owner]*Task
		want Owner
	}{
		"beside a third's": {map[Owner]*Task{garden: changed, yard: was}, yard},
		"onto an old copy": {map[Owner]*Task{garden: changed}, garden},
	} {
		touched := touchedTasks{owners: []Owner{inbox, garden, yard},
			was: map[string]map[Owner]*Task{"x": {inbox: was, garden: was}}, now: map[string]map[Owner]*Task{"x": c.now}}
		if lost, gained := touched.sides("x"); !slices.Equal(lost, []Owner{inbox}) || !slices.Equal(gained, []Owner{c.want}) {
			t.Errorf("%s: from %v to %v, want to %v", name, lost, gained, c.want)
		}
	}
}

// Two tasks without an id, one open and one closed, aren't one task: a
// write beside them keeps both, and a reader sees both.
func TestUnnamedOpenAndClosedAreTwo(t *testing.T) {
	c := partCase{name: "an edit elsewhere", ids: []string{"o1", "gc"}, hand: func(t *testing.T, f *fixture) {
		done := unnamedTask("Done", "2026-05-02T10:00:00")
		done.ClosedAt = "2026-06-01T08:00:00"
		gardenHand("beds", "tasks.json", unnamedTask("To do", "2026-05-01T10:00:00"))(t, f)
		gardenHand("beds", "closed.json", done)(t, f)
	}, change: func(f *fixture, a, cl []*Task) ([]*Task, []*Task) {
		if open, closed := f.readOpen(asker.User("alice")), f.readClosed(asker.User("alice")); !slices.Contains(ids(open), "") || !slices.Contains(ids(closed), "") {
			t.Errorf("a reader sees open %q, closed %q", ids(open), ids(closed))
		}
		retitle(a, cl, "o1")
		return a, cl
	}}
	for _, all := range []bool{false, true} {
		if r := c.run(t, all, 0, partKill); r.err != nil || r.commits != 1 || len(r.after.tasks[""]) != 2 {
			t.Errorf("every task read %v: err %v, %d commits, %d tasks without an id left", all, r.err, r.commits, len(r.after.tasks[""]))
		}
	}
}
