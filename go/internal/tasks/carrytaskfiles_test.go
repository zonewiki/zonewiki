package tasks

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/taskmodel"
)

// A task moved to another space takes its files along, to who sees the
// task: they lie under the new space's folder, committed, and nothing of
// them, not even an empty folder, stays under the old one (which
// TaskFolderAnywhere would find).
func TestACarriedTasksFilesGoToItsNewSpaceOnly(t *testing.T) {
	t.Parallel()
	cn, id, folder := carryTaskWiki(t)
	garden := taskmodel.SpaceOwner("garden")
	if err := carryToGarden(t, cn, id); err != nil {
		t.Fatal(err)
	}
	if storeFile(t, cn, filepath.Join(folder(garden), layouttest.Uploads(layouttest.Main), "scan.png")) != "scan" {
		t.Error("the file isn't in the new space's folder")
	}
	if left := x1Under(t, cn, folder(taskmodel.SharedOwner())); left != nil {
		t.Errorf("the old space's folder of the task's files: %v, want gone", left)
	}
	if left := must(cn.UncommittedFiles()); len(left) != 0 {
		t.Errorf("left uncommitted: %v", left)
	}
}

// A file of the same name already in the new space's folder (an upload
// since) stays untouched: the carried one fails alone and stays where it
// was, and the task's move goes ahead.
func TestACarryOntoAFileThereLeavesItAndMovesTheTask(t *testing.T) {
	t.Parallel()
	cn, id, folder := carryTaskWiki(t)
	garden := taskmodel.SpaceOwner("garden")
	there := filepath.Join(folder(garden), layouttest.Uploads(layouttest.Main), "scan.png")
	if err := os.MkdirAll(filepath.Dir(there), 0o755); err != nil {
		t.Fatal(err)
	}
	storeByHandAt(t, cn, there, "newer")
	if err := carryToGarden(t, cn, id); err != nil {
		t.Fatal(err)
	}
	if got := storeFile(t, cn, there); got != "newer" {
		t.Errorf("the file there holds %q, want it untouched", got)
	}
	if got := storeFile(t, cn, filepath.Join(folder(taskmodel.SharedOwner()), layouttest.Uploads(layouttest.Main), "scan.png")); got != "scan" {
		t.Errorf("the carried file holds %q where it was", got)
	}
	if task := cn.TaskFiles.Find(id); task == nil || task.Owner != garden {
		t.Errorf("the task: %+v, want it in garden", task)
	}
}

// A folder of the task's files that can't all be listed refuses the move
// before anything moves: never read as "no files".
func TestACarryWhoseFilesCantBeListedRefusesTheMove(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "a folder its mode makes unlistable")
	cn, id, folder := carryTaskWiki(t)
	assets := filepath.Join(folder(taskmodel.SharedOwner()), layouttest.Uploads(layouttest.Main))
	if err := os.Chmod(assets, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(assets, 0o755) })
	if err := carryToGarden(t, cn, id); err == nil {
		t.Fatal("the move went through")
	}
	_ = os.Chmod(assets, 0o755)
	if task := cn.TaskFiles.Find(id); task == nil || task.Owner != taskmodel.SharedOwner() {
		t.Errorf("the task: %+v, want it still in the main space", task)
	}
	if storeFile(t, cn, filepath.Join(assets, "scan.png")) != "scan" {
		t.Error("the file left its place")
	}
}
