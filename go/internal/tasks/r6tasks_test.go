package tasks

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// On two roots the task files are told checked per store: with no
// repository at the wiki's folder (Data/.git none) the mark of both is
// taken; a mark missing dev's line leaves dev alone unchecked, and of
// the shared owner (main's) and dev's only dev's is read again; a store
// without its repository (ops) is unchecked alone.
func TestR6TasksUncheckedPerStore(t *testing.T) {
	tk := r5MarkSplit(t)
	tk.markTasksChecked(true)
	if got := tk.tasksUnchecked(); len(got) != 0 || !tk.TasksChecked() {
		t.Fatalf("the mark just written: unchecked %v", got)
	}
	owners := []access.Owner{taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")}
	full, err := os.ReadFile(tk.TasksCheckedPath())
	if err != nil {
		t.Fatal(err)
	}
	mainOnly := "2 users=true head=" + string(r5MarkHead(t, tk, "main")) + "@main\n"
	if err := os.WriteFile(tk.TasksCheckedPath(), []byte(mainOnly), 0o666); err != nil {
		t.Fatal(err)
	}
	unchecked := tk.tasksUnchecked()
	if !slices.Equal(slices.Collect(maps.Keys(unchecked)), []storage.StoreKey{"dev"}) || tk.TasksChecked() {
		t.Errorf("a mark without dev's line: unchecked %v", unchecked)
	}
	if got := tk.ownersIn(owners, unchecked); !slices.Equal(got, owners[1:]) {
		t.Errorf("owners read again: %v; want dev's alone", got)
	}
	if err := os.WriteFile(tk.TasksCheckedPath(), full, 0o666); err != nil {
		t.Fatal(err)
	}
	// ops: a store whose folder has no repository (store.HasRepository).
	if err := os.Mkdir(filepath.Join(tk.Cfg.Data, "ops"), 0o777); err != nil {
		t.Fatal(err)
	}
	tk.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev", "ops"})
	if got := tk.tasksUnchecked(); !got["ops"] || got["main"] || got["dev"] {
		t.Errorf("ops without its repository: unchecked %v; want ops alone", got)
	}
	if got := tk.ownersIn(owners, nil); got != nil {
		t.Errorf("none unchecked: %v read again", got)
	}
}

// On two roots a task file an earlier run left uncommitted in main is
// committed at the start, in main, though the wiki's folder has no
// repository of its own.
func TestR6LeftTaskFilesCommittedInTheirStore(t *testing.T) {
	tk := r5MarkSplit(t)
	file := filepath.Join(tk.TaskFiles.Dir(taskmodel.SharedOwner()), "tasks.json")
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("[]\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	rel, _ := tk.WikiRel(file)
	if _, ok := tk.TaskFiles.FileOwner(rel); !ok {
		t.Fatalf("%s is no task file", rel)
	}
	tk.CommitLeftTaskFiles()
	h, err := tk.HistoryIn("main")
	if err != nil {
		t.Fatal(err)
	}
	left, err := h.Unversioned(context.Background(), storage.UnversionedAsk{In: storage.Whole()})
	if err != nil || len(left) != 0 {
		t.Errorf("main after the start: %v left uncommitted, %v", left, err)
	}
}
