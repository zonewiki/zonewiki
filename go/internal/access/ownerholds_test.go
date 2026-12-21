package access

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// putTestFile writes text to rel in wk's data, for a test.
func putTestFile(t *testing.T, ac *Access, rel, text string) {
	t.Helper()
	if store.OpenerInUse() != nil { // a file by hand in the wiki's own store
		accessByHand(t, ac, rel, &text)
		return
	}
	path := filepath.Join(ac.Cfg.Data, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

const oneTaskJSON = `[{"id":"t1","title":"Water","created_at":"2026-01-01T00:00:00Z"}]`

func mustDo(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// The removal itself refuses a place's folder that is a link, whoever
// calls it: nothing of the folder linked to is deleted. Here the store
// garden's own folder is put back as a link to another folder.
func TestRemovePlaceFolderNeverReadsThroughALink(t *testing.T) {
	accessOnDiskOnly(t, "a folder behind a link only a disk has")
	t.Parallel()
	ac := opsAccess(t)
	storetest.GitOn(t, ac.Store, "garden") // the link lies where a store's folder does
	outside := t.TempDir()
	mustDo(t, os.WriteFile(filepath.Join(outside, "kept.md"), []byte("# Kept\n"), 0o644))
	garden := filepath.Join(ac.Cfg.Data, "garden")
	mustDo(t, os.Rename(garden, filepath.Join(t.TempDir(), "garden")))
	mustDo(t, os.Symlink(outside, garden))
	if err := ac.RemovePlaceFolder(AsUser("alice"), "garden", "Remove", true); err == nil {
		t.Error("a linked folder was removed")
	}
	if !pagefiles.Exists(filepath.Join(outside, "kept.md")) {
		t.Error("the file linked to is gone")
	}
}
