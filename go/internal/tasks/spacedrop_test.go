package tasks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// The mark loses the space's line alone, and a commit noted before doesn't
// bring it back; a mark with a line that isn't one is an error and stays.
func TestDropTasksMarkTakesTheKeysLine(t *testing.T) {
	tk := testTasks(t, nil)
	heads := map[storage.StoreKey]storage.Version{}
	for _, key := range []storage.StoreKey{"main", "dev", "dev2", "dev-x", "~/alice/dev", "~/alicia/dev"} {
		heads[key] = storage.Version(strings.Repeat("a", 40))
	}
	tk.tasksSetUp.commits = map[storage.StoreKey]storage.Version{"dev": "x", "dev2": "y"}
	mark := TasksCheckedMark(heads)
	if err := os.WriteFile(tk.TasksCheckedPath(), []byte(mark), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, key := range []storage.StoreKey{"dev", "dev", "~/alice/dev"} {
		delete(heads, key)
		if err := tk.DropTasksMark(key); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(tk.TasksCheckedPath()); string(b) != TasksCheckedMark(heads) {
			t.Errorf("%s: %s", key, b)
		}
	}
	if len(tk.tasksSetUp.commits) != 1 || tk.tasksSetUp.commits["dev2"] != "y" {
		t.Errorf("the commits to follow: %v", tk.tasksSetUp.commits)
	}
	odd := mark + "something else\n"
	if err := os.WriteFile(tk.TasksCheckedPath(), []byte(odd), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := tk.DropTasksMark("dev"); err == nil {
		t.Error("a mark with an odd line was taken")
	}
	if b, _ := os.ReadFile(tk.TasksCheckedPath()); string(b) != odd {
		t.Errorf("written over: %s", b)
	}
}

// The docs saved of the space's task archives go, a neighbour's stay; one
// that doesn't say whose it is stays and is an error.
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
	bad := tk.StatePath("index", "tasks", "bad.gob")
	if err := os.WriteFile(bad, []byte("no gob"), 0o600); err != nil {
		t.Fatal(err)
	}
	there := func(path string) bool { _, err := os.Stat(path); return err == nil }
	if err := tk.DropArchiveDocs("dev"); err == nil || !there(bad) {
		t.Errorf("the damaged one: %v", err)
	}
	_ = os.Remove(bad)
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
