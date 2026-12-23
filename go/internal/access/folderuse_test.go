package access

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/store/storetest"
)

// FolderUse tells a folder holding something from one holding nothing
// (empty on disk, or not there), a file or a link at the folder's name
// from a folder, and says an error where the store can't see in (a link
// on the way), never "nothing there".
func TestFolderUseSaysWhatTheStoreHoldsAtAFolder(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, map[string]string{"main/index": "# Home\n", "main/full/deep/page": "# P\n"})
	data := filepath.Join(ac.Cfg.Data, "main")
	disk := !storetest.KeptWhole()                           // a file or link at a folder's name only a disk has
	for _, p := range []string{"empty/inner", "linked-to"} { // on another store an empty folder is none
		if err := os.MkdirAll(filepath.Join(data, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if disk {
		if err := os.WriteFile(filepath.Join(data, "plain"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("linked-to", filepath.Join(data, "link")); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		rel             string
		held, notFolder bool
		fails           bool
	}{
		{rel: "main/full", held: true},
		{rel: "main/full/deep", held: true},
		{rel: "main/empty"},
		{rel: "main/gone"},
		{rel: "main/plain", held: true, notFolder: true},
		{rel: "main/link", held: true, notFolder: true},
		{rel: "main/link/below", fails: true},
	} {
		if !disk && (c.rel == "main/plain" || strings.HasPrefix(c.rel, "main/link")) {
			continue
		}
		held, notFolder, err := ac.FolderUse(c.rel)
		if held != c.held || notFolder != c.notFolder || (err != nil) != c.fails {
			t.Errorf("%s: held %v, no folder %v, %v; want %v, %v, failing %v", c.rel, held, notFolder, err, c.held, c.notFolder, c.fails)
		}
	}
}
