package history

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/place"
)

// Under SpaceStores each space's repository gets the layout's uploads'
// globs as they lie inside it (NoDeltaForUploadsIn), the same for a
// made space, a user's home and a private space, written once; a wiki
// kept whole keeps the one repository's globs; a folder without .git
// gets none.
func TestNoDeltaForUploadsPerSpaceRepo(t *testing.T) {
	t.Parallel()
	inside := "_assets/** -delta\n_tasks/files/*/_assets/** -delta\n"
	whole := strings.Join(nodeltaLines(place.OneStore.UploadFolderGlobs()), "")
	for _, c := range []struct {
		layout place.StoreLayout
		store  string
		want   string
	}{
		{place.SpaceStores, "main", inside},
		{place.SpaceStores, "dev", inside},
		{place.SpaceStores, "~/alice/home", inside},
		{place.SpaceStores, "~/alice/journal", inside},
		{place.OneStore, "", whole},
	} {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, ".git"), 0o777); err != nil {
			t.Fatal(err)
		}
		NoDeltaForUploadsIn(dir, c.layout, c.store, false)
		NoDeltaForUploadsIn(dir, c.layout, c.store, false)
		if b, err := os.ReadFile(filepath.Join(dir, ".git", "info", "attributes")); err != nil || string(b) != c.want {
			t.Errorf("%v %q: %q, %v; want %q", c.layout, c.store, b, err, c.want)
		}
	}
	bare := t.TempDir()
	NoDeltaForUploadsIn(bare, place.SpaceStores, "main", false)
	if _, err := os.Lstat(filepath.Join(bare, ".git")); !os.IsNotExist(err) {
		t.Errorf("a folder without .git got one: %v", err)
	}
}

// nodeltaLines: each glob's attribute line, as written.
func nodeltaLines(globs []string) []string {
	out := make([]string, len(globs))
	for i, g := range globs {
		out[i] = g + "/** -delta\n"
	}
	return out
}
