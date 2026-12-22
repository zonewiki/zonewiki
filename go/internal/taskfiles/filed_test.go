package taskfiles

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"zonewiki/internal/storage"
)

// Filed is told the tasks of the files a landing placed: of all where it
// was made, or made in part (the rest lands at the start), of none where
// it was refused; where a failed write couldn't be taken back, of the files
// left changed alone, so a new task that isn't there keeps its claim, and
// with it its uploader's files.
func TestFiledIsToldTheTasksOfTheFilesPlaced(t *testing.T) {
	const a, b = "main/_tasks/tasks.json", "dev/_tasks/tasks.json"
	takeBack := fmt.Errorf("%w: %w: denied", storage.ErrNotCommitted, storage.ErrTakeBack)
	for _, c := range []struct {
		name    string
		err     error
		written []string
		want    []string
	}{
		{"made", nil, []string{a}, []string{"x", "y"}},
		{"not committed", storage.ErrNotCommitted, []string{a}, []string{"x", "y"}},
		{"made in part", madeInPartErr{storage.ErrChanged}, []string{a}, []string{"x", "y"}},
		{"made in part, a part not taken back", madeInPartErr{takeBack}, []string{a}, []string{"x", "y"}},
		{"not taken back", takeBack, []string{a}, []string{"x"}},
		{"not taken back, which files not said", takeBack, nil, []string{"x", "y"}},
		{"refused", storage.ErrChanged, []string{a}, nil},
		{"failed", errors.New("disk full"), []string{a}, nil},
	} {
		f := newStore(t, "alice")
		var got []string
		f.Filed = func(ids map[string]bool) { got = slices.Sorted(maps.Keys(ids)) }
		tl := &taskLanding{last: map[string][]*Task{a: {{ID: "X"}}, b: {{ID: "y"}}}}
		f.settle(tl, storage.Landed{Written: c.written}, c.err)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: told %q, want %q", c.name, got, c.want)
		}
	}
}
