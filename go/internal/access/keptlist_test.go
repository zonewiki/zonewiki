package access

import (
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"zonewiki/internal/plaintest"
)

// A list's first change makes its folder; an entry that no longer counts
// is read by no one, is handed to no change, and is out of the file with
// the next one, not before.
func TestAKeptListDropsWhatNoLongerCounts(t *testing.T) {
	t.Parallel()
	over := map[string]bool{}
	list := keptList[string]{path: filepath.Join(t.TempDir(), ".zone", "kept"), mu: &sync.Mutex{}, cache: &keptCache[string]{},
		live: func(e string) bool { return !over[e] }}
	add := func(e string, had ...string) {
		t.Helper()
		if err := list.change(func(l []string) ([]string, error) {
			if !slices.Equal(l, had) {
				t.Errorf("handed to the change that adds %q: %q, want %q", e, l, had)
			}
			return append(l, e), nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	add("a")
	add("b", "a")
	over["a"] = true
	if got, err := list.read(); err != nil || !slices.Equal(got, []string{"b"}) {
		t.Errorf("read: %q, %v; want b alone", got, err)
	}
	if got := plaintest.FileText(t, list.path); got != "[\n  \"a\",\n  \"b\"\n]\n" {
		t.Errorf("the file, read alone, is changed: %q", got)
	}
	add("c", "b")
	if got := plaintest.FileText(t, list.path); got != "[\n  \"b\",\n  \"c\"\n]\n" {
		t.Errorf("the file after the next change: %q", got)
	}
	if fi, err := os.Stat(list.path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the file's mode: %v, %v; want 0600", fi, err)
	}
}
