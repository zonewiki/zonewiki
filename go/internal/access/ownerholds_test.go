package access

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/pagefiles"

	"zonewiki/internal/taskmodel"
)

// putTestFile writes text to rel in wk's data, for a test.
func putTestFile(t *testing.T, ac *Access, rel, text string) {
	t.Helper()
	path := filepath.Join(ac.Cfg.Data, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

const oneTaskJSON = `[{"id":"t1","title":"Water","created_at":"2026-01-01T00:00:00Z"}]`

// What a space's task folder holds is said by a strict read: a list folder
// the registry doesn't name is a list (by its folder's name), a task in no
// list is counted, and a registry that can't be read is an error, never
// "nothing".
func TestOwnerHoldsReadsTheFilesStrictly(t *testing.T) {
	t.Parallel()
	ac := opsAccess(t)
	garden := taskmodel.SpaceOwner("garden")
	if held, err := ac.OwnerHolds(garden); err != nil || held.Any() {
		t.Fatalf("an empty space holds %+v, %v", held, err)
	}
	putTestFile(t, ac, "spaces/garden/_tasks/lists/x/tasks.json", oneTaskJSON)
	held, err := ac.OwnerHolds(garden)
	if err != nil || !slices.Equal(held.Lists, []string{"x"}) || held.Tasks != 1 {
		t.Errorf("a list folder with no entry: %+v, %v", held, err)
	}
	putTestFile(t, ac, "spaces/garden/_tasks/lists.json", "{not json")
	if _, err := ac.OwnerHolds(garden); err == nil {
		t.Error("an unreadable registry read as an answer")
	}
}

// Whatever in the task folder can't be read, or isn't what Zonewiki
// writes there, is an error naming it (relative to the data folder), not
// "nothing": a registry that is a link leading nowhere or of the wrong
// shape, a link among the list folders, a folder or file it may not read.
func TestOwnerHoldsNamesWhatItCantRead(t *testing.T) {
	t.Parallel()
	const dir = "spaces/garden/_tasks"
	for _, c := range []struct {
		name, want string
		put        func(t *testing.T, root string)
	}{
		{"dangling registry", dir + "/lists.json", func(t *testing.T, root string) {
			mustDo(t, os.Symlink("/nowhere", filepath.Join(root, dir, "lists.json")))
		}},
		{"registry's shape", dir + "/lists.json", func(t *testing.T, root string) {
			mustDo(t, os.WriteFile(filepath.Join(root, dir, "lists.json"), []byte(`{"lists": 5}`), 0o644))
		}},
		{"linked list folder", dir + "/lists/x", func(t *testing.T, root string) {
			mustDo(t, os.MkdirAll(filepath.Join(root, dir, "lists"), 0o755))
			mustDo(t, os.Symlink(t.TempDir(), filepath.Join(root, dir, "lists/x")))
		}},
		{"lists folder", dir + "/lists/", func(t *testing.T, root string) {
			mustDo(t, os.MkdirAll(filepath.Join(root, dir, "lists/x"), 0o755))
			mustDo(t, os.Chmod(filepath.Join(root, dir, "lists"), 0))
		}},
		{"task folder", dir + "/", func(t *testing.T, root string) {
			mustDo(t, os.Chmod(filepath.Join(root, dir), 0))
		}},
	} {
		ac := opsAccess(t)
		mustDo(t, os.MkdirAll(filepath.Join(ac.Cfg.Data, dir), 0o755))
		c.put(t, ac.Cfg.Data)
		if _, err := os.ReadDir(filepath.Join(ac.Cfg.Data, c.want)); strings.HasSuffix(c.want, "/") && err == nil {
			continue // root reading past the mode: run with DAC_OVERRIDE and DAC_READ_SEARCH dropped
		}
		_, err := ac.OwnerHolds(taskmodel.SpaceOwner("garden"))
		if err == nil || !strings.HasPrefix(err.Error(), c.want+" ") {
			t.Errorf("%s: %v", c.name, err)
		}
		os.Chmod(filepath.Join(ac.Cfg.Data, dir), 0o755)
		os.Chmod(filepath.Join(ac.Cfg.Data, dir, "lists"), 0o755)
	}
}

func mustDo(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// The removal itself refuses a place's folder that is a link, whoever
// calls it: nothing of the folder linked to is deleted.
func TestRemovePlaceFolderNeverReadsThroughALink(t *testing.T) {
	t.Parallel()
	ac := opsAccess(t)
	outside := t.TempDir()
	mustDo(t, os.WriteFile(filepath.Join(outside, "kept.md"), []byte("# Kept\n"), 0o644))
	mustDo(t, os.Symlink(outside, filepath.Join(ac.Cfg.Data, "spaces/linked")))
	if err := ac.RemovePlaceFolder(AsUser("alice"), "spaces/linked", "Remove", true); err == nil {
		t.Error("a linked folder was removed")
	}
	if !pagefiles.Exists(filepath.Join(outside, "kept.md")) {
		t.Error("the file linked to is gone")
	}
}
