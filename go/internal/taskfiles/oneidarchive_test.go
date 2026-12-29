package taskfiles

import (
	"errors"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/taskmodel"
)

// A task archived in a month whose archive where it goes holds one of its
// id: another owner's stays, the write refused; an older copy of itself
// gives way. That archive is read only to file the task there.
func TestAnArchivedTaskTakesThePlaceOfItsOwnCopyAlone(t *testing.T) {
	const from = "main/_tasks/closed-2026-02.json"
	text := func(title string) string {
		return `[{"id":"x","title":"` + title + `","closed_at":"2026-02-03T09:00:00"}]`
	}
	for name, c := range map[string]struct {
		into string
		to   func(*Task)
		want error
	}{
		"another owner's": {"~/alice/home/_tasks/closed-2026-02.json", func(x *Task) { x.Owner = taskmodel.UserOwner("alice") }, ErrIDTaken},
		"its own older":   {"main/_tasks/lists/later/closed-2026-02.json", func(x *Task) { x.List = "later" }, nil},
	} {
		t.Run(name, func(t *testing.T) {
			f, alice := newStore(t, "alice"), asker.User("alice")
			f.put(t, from, text("Moved"))
			f.put(t, c.into, text("There"))
			f.Lock()
			active, closed, err := f.ReadTaskForWriteLocked(alice, taskmodel.TaskRef{ID: "x"})
			if err != nil || len(closed) != 1 || closed[0].Title != "Moved" {
				t.Fatalf("read %d closed tasks, %v", len(closed), err)
			}
			c.to(closed[0])
			err = f.WriteBothLocked(alice, active, closed, "Move")
			f.Unlock()
			if !errors.Is(err, c.want) {
				t.Errorf("answered %v, want %v", err, c.want)
			}
			titles := map[string]string{}
			for _, rel := range []string{from, c.into} {
				tasks, _ := taskmodel.Parse([]byte(f.text(t, rel)))
				for _, x := range tasks {
					titles[rel] += x.Title
				}
			}
			if there := titles[c.into]; c.want != nil && (there != "There" || titles[from] != "Moved") || c.want == nil && (there != "Moved" || titles[from] != "") {
				t.Errorf("the files hold %v", titles)
			}
		})
	}
}

// What the owner a task goes to has already is never taken for nothing: a
// file of theirs that can't be parsed, a folder whose archives can't be
// listed and open moves that can't be told refuse the task.
func TestATaskGoesNowhereWhatIsThereCantBeTold(t *testing.T) {
	alice, main := taskmodel.UserOwner("alice"), taskmodel.SharedOwner()
	for name, wiki := range map[string]func(t *testing.T) *fixture{
		"a broken archive": func(t *testing.T) *fixture {
			f := newStore(t, "alice")
			f.put(t, "main/_tasks/closed-2025-01.json", "[{broken")
			return f
		},
		"archives not listed": archivesStrictStore,
		"open moves untold": func(t *testing.T) *fixture {
			f := newStore(t, "alice")
			f.OpenMoves = func() ([]OpenMove, error) { return nil, errors.New("no disk") }
			return f
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := wiki(t)
			f.put(t, "~/alice/home/_tasks/tasks.json", `[{"id":"x","title":"X"}]`)
			f.Lock()
			defer f.Unlock()
			err := f.oneOfEachID([]planned{{path: f.OpenPath(alice), owner: alice}, {path: f.OpenPath(main), owner: main, tasks: []*Task{task("x", main, "")}}})
			if !errors.Is(err, ErrCorrupt) {
				t.Errorf("answered %v, want ErrCorrupt", err)
			}
		})
	}
}

// A list's change is open in part while an open move has put its owner's
// registry in place and has a file left to do, and where that can't be told.
func TestAListsChangeIsPartOpenWhileItsMoveIs(t *testing.T) {
	const registry, file = "main/_tasks/lists.json", "main/_tasks/tasks.json"
	f := newStore(t, "alice")
	for _, c := range []struct {
		name  string
		moves []OpenMove
		err   error
		want  bool
	}{
		{"open", []OpenMove{{ID: "s1", Placed: []string{registry}, Open: []string{file}}}, nil, true},
		{"the registry not in place", []OpenMove{{ID: "s1", Open: []string{registry, file}}}, nil, false},
		{"nothing left", []OpenMove{{ID: "s1", Placed: []string{registry, file}}}, nil, false},
		{"finished", nil, nil, false},
		{"untold", nil, errors.New("no disk"), true},
	} {
		f.OpenMoves = func() ([]OpenMove, error) { return c.moves, c.err }
		if got := f.ListsPartOpen(taskmodel.SharedOwner()); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
		if f.ListsPartOpen(taskmodel.UserOwner("alice")) != (c.err != nil) {
			t.Errorf("%s: said of alice's lists too", c.name)
		}
	}
}
