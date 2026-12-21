package spaces

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// On two roots (Data/main, Data/dev under place.SpaceStores, each its
// own repository) what a folder holds unkept is asked of the store of
// each file: dev's committed file is kept, one never committed isn't,
// nor one in no store.
func TestHistoryByRelAsksUnkeptOfEachFilesStore(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil || store.OpenerInUse() != nil {
		t.Skip("no git, or the wiki kept in another store")
	}
	w := testSpaces(t, map[string]string{"main/a": "# A\n", "dev/kept": "# Kept\n"})
	w.Content.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev"})
	w.Content.Cfg.Caps.History = true
	if err := w.Content.GitSetup(); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"dev/new.md", "top.md"} { // top.md in no store
		if err := os.WriteFile(filepath.Join(w.Content.Cfg.Data, filepath.FromSlash(rel)), []byte("# New\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	got := w.Spaces.unkeptFiles("dev", []string{"dev/kept.md", "dev/new.md", "top.md"})
	if !slices.Equal(got, []string{"dev/new.md", "top.md"}) {
		t.Errorf("unkeptFiles: %q; want dev/new.md and top.md", got)
	}
}
