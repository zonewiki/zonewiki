package taskfiles

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// Filed is told the tasks a landing saved: all where it was made, committed
// or not, none where it was refused; where it is in place in part (a failed
// write not taken back, files put back by a person's git, a later part of a
// sequence not landed), those the files left in place hold, so a new task
// that isn't there keeps its claim, and with it its uploader's files.
func TestFiledIsToldTheTasksOfTheFilesPlaced(t *testing.T) {
	const a, b = "main/_tasks/tasks.json", "dev/_tasks/tasks.json"
	takeBack := fmt.Errorf("%w: %w: denied", storage.ErrNotCommitted, storage.ErrTakeBack)
	if TasksFilesTakenBack != nil {
		takeBack = TasksFilesTakenBack(t)
	}
	for _, c := range []struct {
		name    string
		err     error
		written []string
		want    []string
	}{
		{"made", nil, []string{a}, []string{"x", "y"}},
		{"not committed", storage.ErrNotCommitted, []string{a, b}, []string{"x", "y"}},
		{"made in part", madeInPartErr{storage.ErrChanged}, []string{a}, []string{"x"}},
		{"made in part, all its files in place", madeInPartErr{storage.ErrChanged}, []string{a, b}, []string{"x"}}, // b's by hand since
		{"made in part, a part before not committed", madeInPartErr{errors.Join(storage.ErrNotCommitted, storage.ErrChanged)}, []string{a}, []string{"x"}},
		{"not taken back", takeBack, []string{a}, []string{"x"}},
		{"not taken back, a file by hand since", takeBack, []string{b}, nil},
		{"not taken back, which files not said", takeBack, nil, nil},
		{"put back in part", fmt.Errorf("%w: %w", takeBack, storage.ErrPutBack), []string{a}, []string{"x"}},
		{"put back", fmt.Errorf("%w: %w", storage.ErrChanged, storage.ErrPutBack), nil, nil},
		{"refused", storage.ErrChanged, []string{a}, nil},
		{"failed", errors.New("disk full"), []string{a}, nil},
	} {
		f := newStore(t, "alice")
		f.put(t, a, `[{"id":"X","title":"X"}]`)
		if slices.Contains(c.want, "y") {
			f.put(t, b, `[{"id":"y","title":"Y"}]`)
		} else {
			f.put(t, b, `[{"id":"z","title":"By hand"}]`)
		}
		var got []string
		f.Filed = func(ids map[string]bool) { got = slices.Sorted(maps.Keys(ids)) }
		tl := &taskLanding{last: map[string][]*Task{a: {{ID: "X"}}, b: {{ID: "y"}}}}
		f.settle(tl, storage.Landed{Written: c.written}, c.err)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: told %q, want %q", c.name, got, c.want)
		}
	}
	// So by a landing another plans and makes, which settles it (PlanBothLocked).
	f, alice := newStore(t, "alice"), asker.User("alice")
	f.put(t, a, `[{"id":"x","title":"X"}]`)
	var got []string
	f.Filed = func(ids map[string]bool) { got = slices.Sorted(maps.Keys(ids)) }
	f.Lock()
	defer f.Unlock()
	active, closed, err := f.ReadTaskForWriteLocked(alice, taskmodel.TaskRef{ID: "x"})
	if err != nil || len(active) != 1 {
		t.Fatalf("read %d open tasks, %v", len(active), err)
	}
	active[0].Title = "Later"
	planned, err := f.PlanBothLocked(alice, active, closed)
	if err != nil {
		t.Fatal(err)
	}
	if planned.Settle(storage.Landed{Written: []string{a}}, nil); !slices.Equal(got, []string{"x"}) {
		t.Errorf("a landing planned: told %q, want x", got)
	}
}

// Replaces is told each task a write changes in its owner's files or takes out
// of them, as it was and as it is there then, none the write leaves as it is
// or makes; also where the landing was refused.
func TestReplacesIsToldTheTasksAWriteChangesOrTakesAway(t *testing.T) {
	const a = "main/_tasks/tasks.json"
	f, alice := newStore(t, "alice"), asker.User("alice")
	f.put(t, a, `[{"id":"e","title":"Edited"},{"id":"m","title":"Moved"},{"id":"d","title":"Deleted"},{"id":"s","title":"Same"}]`)
	var got []string
	f.Replaces = func(tasks []Replaced) {
		for _, r := range tasks {
			now := "gone"
			if r.Now != nil {
				now = r.Now.Title
			}
			got = append(got, r.Owner.String()+" "+r.Was.Title+": "+now)
		}
	}
	f.Lock()
	defer f.Unlock()
	active, closed, err := f.ReadForWriteLocked(alice)
	if err != nil || len(active) != 4 {
		t.Fatalf("read %d open tasks, %v", len(active), err)
	}
	active[0].Title, active[1].Owner = "Later", taskmodel.UserOwner("alice")
	planned, err := f.PlanBothLocked(alice, []*Task{active[0], active[1], active[3], {ID: "n", Title: "New", Owner: taskmodel.SharedOwner()}}, closed)
	if err != nil {
		t.Fatal(err)
	}
	planned.Settle(storage.Landed{}, storage.ErrChanged)
	main := taskmodel.SharedOwner().String()
	if want := []string{main + " Edited: Later", main + " Moved: gone", main + " Deleted: gone"}; !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want))) {
		t.Errorf("told %q, want %q", got, want)
	}
	got = nil
	if _, perr, lerr := planFiledLand(t, f, []Owner{taskmodel.SharedOwner()}, planFiledRetitle("Filed")); perr != nil || lerr != nil {
		t.Fatal(perr, lerr)
	}
	if want := main + " Same: Filed"; !slices.Contains(got, want) {
		t.Errorf("a filing told %q, want %q too", got, want)
	}
}
