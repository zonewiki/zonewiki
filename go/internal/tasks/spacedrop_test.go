package tasks

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// The docs saved of the space's task archives go, a neighbour's stay; one
// that doesn't say whose it is goes too, a link itself and not what it
// leads to, and one that can't be read stays and is an error.
func TestDropArchiveDocsTakesTheKeysArchives(t *testing.T) {
	tk := testTasks(t, nil)
	if err := tk.DropArchiveDocs("dev"); err != nil {
		t.Fatalf("none: %v", err)
	}
	saved := map[string]string{}
	for _, key := range []string{"dev", "dev2", "dev-x", "DEV", "~/alice/dev", "~/alicia/dev"} {
		path := filepath.Join(tk.Cfg.Data, filepath.FromSlash(key), "_tasks", "archive", "2026-01.md")
		tk.SaveArchiveDocs(path, "stamp", nil)
		saved[key] = tk.ArchiveDocsPath(path)
	}
	in := func(name string) string { return tk.StatePath("index", "tasks", name) }
	there := func(path string) bool { _, err := os.Lstat(path); return err == nil }
	outside := filepath.Join(t.TempDir(), "outside")
	if err := errors.Join(os.WriteFile(in("bad.gob"), []byte("no gob"), 0o600), os.WriteFile(outside, []byte("no gob"), 0o600),
		os.Symlink(outside, in("link.gob")), os.Symlink(outside+"-none", in("nowhere.gob")), os.MkdirAll(in("folder.gob"), 0o700)); err != nil {
		t.Fatal(err)
	}
	if err := tk.DropArchiveDocs("dev"); err == nil || strings.Count(err.Error(), "\n") > 0 || !there(in("folder.gob")) {
		t.Errorf("one that can't be read: %v", err)
	}
	for _, name := range []string{"bad.gob", "link.gob", "nowhere.gob"} {
		if there(in(name)) {
			t.Errorf("%s is still there", name)
		}
	}
	if !there(outside) {
		t.Error("what a link leads to is gone")
	}
	_ = os.Remove(in("folder.gob"))
	for _, key := range []storage.StoreKey{"dev", "~/alice/dev"} {
		if err := tk.DropArchiveDocs(key); err != nil {
			t.Error(err)
		}
	}
	for key, file := range saved {
		if want := key != "dev" && key != "~/alice/dev"; there(file) != want {
			t.Errorf("%s: there %v, want %v", key, !want, want)
		}
	}
}
