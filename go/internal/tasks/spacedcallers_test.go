package tasks

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// R7f: the task files' folders and paths as the wiki's layout files
// them, the OneStore answers unchanged beside them.

// spacedCallersTasks: a test wiki on SpaceStores (main, dev,
// ~/alice/home), with files written at their rels below Data.
func spacedCallersTasks(t *testing.T, files ...string) *Tasks {
	t.Helper()
	if store.OpenerInUse() != nil {
		t.Skip("the wiki kept in another store")
	}
	tk := testTasks(t, map[string]string{"main/a": "# A\n", "dev/b": "# B\n", "~/alice/home/c": "# C\n"})
	tk.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev", "~/alice/home"})
	for _, f := range files {
		abs := filepath.Join(tk.Cfg.Data, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte("bytes"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return tk
}

func TestSpacedCallersTaskFilesTouched(t *testing.T) {
	for _, c := range []struct {
		path       string
		one, split bool
	}{
		{"_tasks/tasks.json", true, false},
		{"main/_tasks/tasks.json", false, true},
		{"spaces/~/alice/_tasks/tasks.json", true, false},
		{"~/alice/home/_tasks/tasks.json", false, true},
		{"spaces/dev/_tasks/tasks.json", true, false},
		{"spaces/dev/_tasks/files/t1/_assets/a.png", true, false},
		{"dev/_tasks/tasks.json", false, true},
		{"~/alice/journal/_tasks/tasks.json", false, true},
		{"dev/notes/x.md", false, false},
		{"spaces/dev/notes/x.md", false, false},
		{"Main/_tasks/tasks.json", false, false},
		{"main/x.md", false, false},
	} {
		if got := taskFilesTouched(place.OneStore, []string{c.path}); got != c.one {
			t.Errorf("OneStore: taskFilesTouched(%q) = %v, want %v", c.path, got, c.one)
		}
		if got := taskFilesTouched(place.SpaceStores, []string{c.path}); got != c.split {
			t.Errorf("SpaceStores: taskFilesTouched(%q) = %v, want %v", c.path, got, c.split)
		}
	}
}

func TestSpacedCallersTaskFilesHome(t *testing.T) {
	const id = "t1"
	dev := &access.Task{ID: id, Owner: taskmodel.SpaceOwner("dev")}
	tk := testTasks(t, nil)
	if got, ok := tk.taskFilesHome(id, "", dev); !ok || got != "spaces/dev/_tasks/files/t1" {
		t.Errorf("OneStore: dev's task's files home %q, %v", got, ok)
	}
	tk = spacedCallersTasks(t)
	if got, ok := tk.taskFilesHome(id, "", dev); !ok || got != "dev/_tasks/files/t1" {
		t.Errorf("SpaceStores: dev's task's files home %q, %v", got, ok)
	}
	if _, ok := tk.taskFilesHome("../x", "", &access.Task{ID: "../x", Owner: taskmodel.SharedOwner()}); ok {
		t.Error("SpaceStores: an id no folder is named has a home")
	}
}

func TestSpacedCallersTaskFolderElsewhere(t *testing.T) {
	tk := spacedCallersTasks(t, "dev/_tasks/files/t1/_assets/a.png")
	if !tk.TaskFolderElsewhere("t1", taskmodel.SharedOwner()) {
		t.Error("dev's folder of t1 doesn't take the id up for main")
	}
	if tk.TaskFolderElsewhere("t1", taskmodel.SpaceOwner("dev")) {
		t.Error("dev's own folder of t1 takes the id up for dev")
	}
}

func TestSpacedCallersMayCarryTaskFiles(t *testing.T) {
	// A file where dev's _assets folder would go: the carry is refused,
	// which it is only where both folders are read as SpaceStores files them.
	tk := spacedCallersTasks(t, "main/_tasks/files/t1/_assets/a.png", "dev/_tasks/files/t1/_assets")
	task := &access.Task{ID: "t1", Owner: taskmodel.SharedOwner()}
	if err := tk.MayCarryTaskFiles(task, taskmodel.SpaceOwner("dev"), "general"); err == nil {
		t.Error("the files of main's t1 may go to dev, onto a file where their folder goes")
	}
}

func TestSpacedCallersMendAdd(t *testing.T) {
	tk := spacedCallersTasks(t, "main/_tasks/files/t1/_assets/a.png", "Main/_tasks/files/t1/_assets/b.png")
	m := taskFilesMend{files: tk.FileStore(), layout: tk.Layout(), storeOf: tk.StoreOf, taken: map[string]bool{}}
	m.add(&taskFilesAt{id: "t1", here: "main/_tasks/files/t1", to: "dev/_tasks/files/t1", entries: []storage.Entry{
		{Rel: "main/_tasks/files/t1/_assets/a.png", Kind: storage.KindTask},
	}})
	if len(m.writes) != 0 {
		t.Errorf("main's upload of t1: %+v; want it to stay: no move crosses stores", m.writes)
	}
	m = taskFilesMend{files: tk.FileStore(), layout: tk.Layout(), storeOf: tk.StoreOf, taken: map[string]bool{}}
	m.add(&taskFilesAt{id: "t1", here: "Main/_tasks/files/t1", to: "dev/_tasks/files/t1", entries: []storage.Entry{
		{Rel: "Main/_tasks/files/t1/_assets/b.png", Kind: storage.KindTask},
	}})
	if len(m.writes) != 0 {
		t.Errorf("an upload in Main, no store's: %+v; want it to stay", m.writes)
	}
}

// MendTaskFiles with a folder of a task's files in another store than
// its task's (dev's t1, its files in main's folder): an upload that dev's
// folder holds with the same bytes goes from main's (a removal in main's
// store), one it doesn't hold stays, logged (no move crosses stores);
// the one doesn't refuse the other: the mend lands.
func TestMendTaskFilesAcrossStoresLeavesWhatCantGo(t *testing.T) {
	tk := spacedCallersTasks(t, "main/_tasks/files/t1/_assets/a.png", "main/_tasks/files/t1/_assets/b.png", "dev/_tasks/files/t1/_assets/b.png")
	withGroups(t, tk, nil, "alice:dev")
	if err := os.WriteFile(filepath.Join(tk.Cfg.Data, "dev", "_tasks", "tasks.json"), []byte(`[{"id":"t1","title":"T"}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	tk.MendTaskFiles()
	for rel, want := range map[string]bool{"main/_tasks/files/t1/_assets/a.png": true, "main/_tasks/files/t1/_assets/b.png": false, "dev/_tasks/files/t1/_assets/b.png": true, "dev/_tasks/files/t1/_assets/a.png": false} {
		if _, err := os.Stat(filepath.Join(tk.Cfg.Data, filepath.FromSlash(rel))); (err == nil) != want {
			t.Errorf("after the mend %s: %v, want there %v", rel, err, want)
		}
	}
}
