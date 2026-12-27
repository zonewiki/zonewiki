package taskfiles

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"zonewiki/internal/storage"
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
}
