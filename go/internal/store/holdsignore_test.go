package store

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// The pages' router is handed place.StoreKeeps: a user's home whose store
// holds only the .gitignore its history was set up with (GitSetup) isn't
// among the users' folders that hold something; one with a page is.
func TestStoreKeepsRedsEGEmptyHomeHoldsNothing(t *testing.T) {
	t.Parallel()
	st, _, _ := perRepoStore(t, false)
	st.repos.Lock()
	st.putKeysLocked([]storage.StoreKey{"main", "~/alice/home", "~/bob/home"})
	st.repos.Unlock()
	for _, key := range []storage.StoreKey{"~/alice/home", "~/bob/home"} {
		if err := os.MkdirAll(st.repoOf(key).dir(), 0o777); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(st.repoOf("~/bob/home").dir(), "p.md"), []byte("# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	oneWaySetUp(t, st)
	if _, err := os.Stat(filepath.Join(st.repoOf("~/alice/home").dir(), place.StoreIgnoreFile)); err != nil {
		t.Fatalf("alice's home got no %s: %v", place.StoreIgnoreFile, err)
	}
	p := st.OpenPages(storage.NameRules{Page: func(string) bool { return true }, File: func(string) bool { return true }})
	got, err := p.Folders(context.Background(), "~")
	if want := []string{"~/bob"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("Folders(~): %q, %v; want %q", got, err, want)
	}
}
