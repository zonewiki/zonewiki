package taskfiles

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/taskmodel"
)

// twinStore: alice's shared file with kept x, and other beside it by hand;
// asked: the titles each KeepText was given, which answers kept, err.
func twinStore(t *testing.T, kept bool, refuse error, other *Task) (f *fixture, asked *[]string) {
	t.Helper()
	f = newStore(t, "alice")
	f.write(t, "alice", []*Task{task("x", taskmodel.SharedOwner(), ""), task("y", taskmodel.SharedOwner(), "")}, nil, "Write")
	text, err := taskmodel.Encode([]*Task{task("x", taskmodel.SharedOwner(), ""), other, task("y", taskmodel.SharedOwner(), "")})
	if err != nil {
		t.Fatal(err)
	}
	f.put(t, "main/_tasks/tasks.json", text)
	asked = &[]string{}
	f.KeepText = func(held map[string][]*Task) (bool, error) {
		if !f.view.TryRLock() {
			t.Error("the view is held while the text is committed")
		} else {
			f.view.RUnlock()
		}
		if f.text(t, "main/_tasks/tasks.json") != text {
			t.Error("asked after the write")
		}
		for _, tasks := range held {
			for _, x := range tasks {
				*asked = append(*asked, x.Title)
			}
		}
		return kept, refuse
	}
	return f, asked
}

// twinEdit: y retitled by alice, under a view held already where held.
func twinEdit(f *fixture, held bool) error {
	f.Lock()
	defer f.Unlock()
	open, closed, err := f.ReadForWriteLocked(asker.User("alice"))
	if err != nil {
		return err
	}
	retitle(open, closed, "y")
	if held {
		f.Hold()
	}
	return f.WriteBothLocked(asker.User("alice"), open, closed, "Edit")
}

// Two different tasks of one id: both texts are kept before the write, a view
// held or not, and by a start's filing; the log says which is kept, by place,
// never by title. Two identical ones, and an ordinary write, ask nothing (so no
// git runs) and say nothing.
func TestADroppedTwinIsKeptFirstAndLogged(t *testing.T) {
	other := task("x", taskmodel.SharedOwner(), "")
	other.Title = "Another"
	listed := task("x", taskmodel.SharedOwner(), "")
	listed.List = "a" // no more than where a stopped move left it
	const line = "different tasks had the one id x: task 1 of main/_tasks/tasks.json is kept, not task 2 of main/_tasks/tasks.json; "
	for _, c := range []struct {
		name  string
		other *Task
		kept  bool
		says  string
	}{
		{"different", other, true, line + "the text of what isn't kept is in the space's history"},
		{"no history", other, false, line + "this wiki keeps no history"},
		{"identical", task("x", taskmodel.SharedOwner(), ""), true, ""},
		{"alike but for the list", listed, true, ""},
		{"no pair", task("z", taskmodel.SharedOwner(), ""), true, ""},
	} {
		for how, write := range map[string]func(f *fixture) error{
			"an edit":           func(f *fixture) error { return twinEdit(f, false) },
			"an edit, the view": func(f *fixture) error { return twinEdit(f, true) },
			"a start": func(f *fixture) error {
				return f.ArchiveOldClosed([]Owner{taskmodel.SharedOwner()}, "Rewritten", "Archived")
			},
		} {
			f, asked := twinStore(t, c.kept, nil, c.other)
			var err error
			said := plaintest.StderrOf(t, func() { err = write(f) })
			want := []string{"Task x", "Another"}
			if c.says == "" {
				want = []string{}
			}
			if err != nil || !slices.Equal(*asked, want) {
				t.Errorf("%s, %s: %v, asked to keep %q, want %q", c.name, how, err, *asked, want)
			}
			if c.says == "" && strings.Contains(said, "different tasks") || strings.Count(said, c.says) < 1 || strings.Contains(said, "Another") {
				t.Errorf("%s, %s: the log %q, want %q", c.name, how, said, c.says)
			}
		}
	}
}

// Where the text can't be kept, the write is refused with that error and a
// start's filing answers it: the file as it was, nothing said of a drop.
func TestADroppedTwinNotKeptRefusesTheWrite(t *testing.T) {
	other := task("x", taskmodel.SharedOwner(), "")
	other.Title = "Another"
	refuse := errors.New("not committed")
	f, _ := twinStore(t, false, refuse, other)
	was := f.text(t, "main/_tasks/tasks.json")
	said := plaintest.StderrOf(t, func() {
		if err := twinEdit(f, false); !errors.Is(err, refuse) {
			t.Errorf("the write: %v", err)
		}
		if err := f.ArchiveOldClosed([]Owner{taskmodel.SharedOwner()}, "Rewritten", "Archived"); !errors.Is(err, refuse) {
			t.Errorf("the filing: %v", err)
		}
	})
	if now := f.text(t, "main/_tasks/tasks.json"); now != was || strings.Contains(said, "different tasks had") {
		t.Errorf("the file %s, the log %q", now, said)
	}
}

// A file changed by hand while the text is committed refuses the write.
func TestAHandEditWhileATwinIsKeptRefusesTheWrite(t *testing.T) {
	other := task("x", taskmodel.SharedOwner(), "")
	other.Title = "Another"
	f, _ := twinStore(t, true, nil, other)
	text := strings.Replace(f.text(t, "main/_tasks/tasks.json"), "Another", "Edited since", 1)
	f.KeepText = func(map[string][]*Task) (bool, error) {
		f.put(t, "main/_tasks/tasks.json", text)
		return true, nil
	}
	if err := twinEdit(f, false); !errors.Is(err, ErrChanged) || f.text(t, "main/_tasks/tasks.json") != text {
		t.Errorf("the write: %v, the file %s", err, f.text(t, "main/_tasks/tasks.json"))
	}
}

// The task kept is told also where the write changes it, and where the other
// is closed.
func TestTheLogSaysWhichTwinIsKept(t *testing.T) {
	f := newStore(t, "alice")
	owner := taskmodel.SharedOwner()
	f.write(t, "alice", []*Task{task("y", owner, ""), task("x", owner, "")}, []*Task{task("z", owner, "2026-06-01T08:00:00")}, "Write")
	closed := task("x", owner, "2026-06-01T09:00:00")
	text, err := taskmodel.Encode([]*Task{task("z", owner, "2026-06-01T08:00:00"), closed})
	if err != nil {
		t.Fatal(err)
	}
	f.put(t, "main/_tasks/closed.json", text)
	said := plaintest.StderrOf(t, func() {
		f.Lock()
		defer f.Unlock()
		open, shut, err := f.ReadForWriteLocked(asker.User("alice"))
		if err == nil {
			retitle(open, shut, "x")
			err = f.WriteBothLocked(asker.User("alice"), open, shut, "Edit")
		}
		if err != nil {
			t.Error(err)
		}
	})
	if want := "task 2 of main/_tasks/closed.json is kept, not task 2 of main/_tasks/tasks.json"; !strings.Contains(said, want) {
		t.Errorf("the log %q, want %q", said, want)
	}
}

// A file left as it lies for an old copy no write may drop yet still holds the
// twin a read keeps, so the other, in a file that is written, is kept first.
func TestATwinBesideAFileLeftAsItLiesIsKeptFirst(t *testing.T) {
	f := oldCopies(t, OpenMove{Unsettled: []string{"x"}})
	f.put(t, "dev/_tasks/tasks.json", "not a task list")
	f.put(t, "main/_tasks/tasks.json", `[{"id":"x","title":"X"},{"id":"a","title":"A","history":[{"at":"2026-06-02T08:00:00","event":"created"}]}]`)
	f.put(t, "main/_tasks/closed.json", `[{"id":"a","title":"Another","closed_at":"2026-06-01T08:00:00"}]`)
	var asked []string
	f.KeepText = func(held map[string][]*Task) (bool, error) {
		for _, tasks := range held {
			for _, x := range tasks {
				asked = append(asked, x.Title)
			}
		}
		return true, nil
	}
	said := plaintest.StderrOf(t, func() {
		if err := f.ArchiveOldClosed([]Owner{taskmodel.SharedOwner()}, "Rewritten", "Archived"); err != nil {
			t.Error(err)
		}
	})
	if f.text(t, "main/_tasks/closed.json") != "[]\n" || !strings.Contains(f.text(t, "main/_tasks/tasks.json"), `"X"`) {
		t.Fatalf("closed.json %q, tasks.json %q", f.text(t, "main/_tasks/closed.json"), f.text(t, "main/_tasks/tasks.json"))
	}
	if !slices.Contains(asked, "Another") || !strings.Contains(said, "of main/_tasks/tasks.json is kept, not task 1 of main/_tasks/closed.json") {
		t.Errorf("asked to keep %q, the log %q", asked, said)
	}
}

// A twin moved to another space is the one the log says is kept.
func TestTheLogSaysAMovedTwinIsKept(t *testing.T) {
	other := task("x", taskmodel.SharedOwner(), "")
	other.Title = "Another"
	f, _ := twinStore(t, true, nil, other)
	said := plaintest.StderrOf(t, func() {
		f.Lock()
		defer f.Unlock()
		open, closed, err := f.ReadForWriteLocked(asker.User("alice"))
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range open {
			if x.ID == "x" {
				x.Owner, x.List = taskmodel.UserOwner("alice"), ""
			}
		}
		if err := f.WriteBothLocked(asker.User("alice"), open, closed, "Move"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(said, "task 1 of main/_tasks/tasks.json is kept, not task 2 of main/_tasks/tasks.json") {
		t.Errorf("the log %q", said)
	}
}
