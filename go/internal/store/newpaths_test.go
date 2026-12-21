package store

import (
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// newPathsInMainSpace: the path layout of st puts rel in main's space
// (place.StoreOf), whatever store keeps it: the new paths. In a file
// every system builds, as the SQLite tests' files may not import place
// (TestOnlyTheWikiAsksTheAccessLayer).
func newPathsInMainSpace(st *Store, rel string) bool {
	space, _, ok := place.StoreOf(st.Layout(), rel)
	return ok && space == place.MainSpaceName
}

// On git the new paths stay a store per space: main/x is kept in main's
// store, its rel there x (TestSQLiteNewPathsOneStore's counterpart).
func TestGitNewPathsStorePerSpace(t *testing.T) {
	st := takeFolderStore(t, "4\n", true, "main/.git")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	if !newPathsInMainSpace(st, "main/x.md") {
		t.Fatalf("layout %v: main/x.md isn't in main's space", st.Layout())
	}
	for _, c := range []struct {
		rel, key, inner string
		ok              bool
	}{{"main/x.md", place.MainSpaceName, "x.md", true}, {"dev/x.md", "dev", "x.md", true}, {"x.md", "", "", false}} {
		if key, inner, ok := st.StoreOf(c.rel); ok != c.ok || key != storage.StoreKey(c.key) || inner != c.inner {
			t.Errorf("StoreOf(%q) = %q, %q, %v; want %q, %q, %v", c.rel, key, inner, ok, c.key, c.inner, c.ok)
		}
	}
}
