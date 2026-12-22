package tasks

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// The mark loses the space's line alone, and a commit noted before doesn't
// bring it back; a line that names no commit goes with it, and a mark that
// can't be read is an error.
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
	odd := TasksCheckedMark(heads) + "something else\n"
	if err := os.WriteFile(tk.TasksCheckedPath(), []byte(odd), 0o600); err != nil {
		t.Fatal(err)
	}
	delete(heads, "dev2")
	if err := tk.DropTasksMark("dev2"); err != nil {
		t.Errorf("a mark with an odd line: %v", err)
	}
	if b, _ := os.ReadFile(tk.TasksCheckedPath()); string(b) != TasksCheckedMark(heads) {
		t.Errorf("with an odd line: %s", b)
	}
	if err := errors.Join(os.Remove(tk.TasksCheckedPath()), os.Mkdir(tk.TasksCheckedPath(), 0o700)); err != nil {
		t.Fatal(err)
	}
	if err := tk.DropTasksMark("dev"); err == nil {
		t.Error("a mark that can't be read was taken for none")
	}
}

// The mark a start itself wrote, with a line without a commit for a store
// with no version, is no damage: the space's line goes.
func TestDropTasksMarkTakesAStartsOwnMark(t *testing.T) {
	tk := testTasks(t, nil)
	tk.SetUpTasks()
	b, err := os.ReadFile(tk.TasksCheckedPath())
	if err != nil || !strings.Contains(string(b), tasksCheckedLine+"@") {
		t.Fatalf("a start's mark has no line without a commit: %q %v", b, err)
	}
	if err := os.WriteFile(tk.TasksCheckedPath(), append(b, TasksCheckedMark(map[storage.StoreKey]storage.Version{"dev": "a1", "dev2": "a2"})...), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := tk.DropTasksMark("dev"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(tk.TasksCheckedPath()); string(b) != TasksCheckedMark(map[storage.StoreKey]storage.Version{"dev2": "a2"}) {
		t.Errorf("the mark is %q", b)
	}
}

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
