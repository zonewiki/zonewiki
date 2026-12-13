package content

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/modetest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// carryTaskWiki: taskMoveWiki with git, a task Sow in the main space's
// board, and an upload of it (scan.png, "scan") in that space's folder of
// its files; the task, and the folder's path on disk for owner.
func carryTaskWiki(t *testing.T) (cn *Content, id string, folder func(owner taskmodel.Owner) string) {
	t.Helper()
	cn = taskMoveWiki(t)
	cn.Cfg.Caps.History = true
	cn.GitSetup()
	id = newTestTask(t, cn, "alice", "Sow", false, "list", "board").ID
	folder = func(owner taskmodel.Owner) string {
		return filepath.Join(cn.Cfg.Data, filepath.FromSlash(place.TaskFilesFolder(owner, id)))
	}
	put := filepath.Join(folder(taskmodel.SharedOwner), "_assets", "scan.png")
	if err := os.MkdirAll(filepath.Dir(put), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(put, []byte("scan"), 0o644); err != nil {
		t.Fatal(err)
	}
	return cn, id, folder
}

// carryToGarden: the task id moved to garden/beds by alice, confirmed.
func carryToGarden(t *testing.T, cn *Content, id string) error {
	t.Helper()
	return moveTask(cn, "alice", id, "garden/beds", confirmOf(t, moveTask(cn, "alice", id, "garden/beds", ""), "garden/beds"))
}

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
	if fileText(t, filepath.Join(folder(garden), "_assets", "scan.png")) != "scan" {
		t.Error("the file isn't in the new space's folder")
	}
	if _, err := os.Lstat(folder(taskmodel.SharedOwner)); !os.IsNotExist(err) {
		t.Errorf("the old space's folder of the task's files: %v, want gone", err)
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
	there := filepath.Join(folder(garden), "_assets", "scan.png")
	if err := os.MkdirAll(filepath.Dir(there), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(there, []byte("newer"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := carryToGarden(t, cn, id); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, there); got != "newer" {
		t.Errorf("the file there holds %q, want it untouched", got)
	}
	if got := fileText(t, filepath.Join(folder(taskmodel.SharedOwner), "_assets", "scan.png")); got != "scan" {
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
	cn, id, folder := carryTaskWiki(t)
	assets := filepath.Join(folder(taskmodel.SharedOwner), "_assets")
	if err := os.Chmod(assets, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(assets, 0o755) })
	if err := carryToGarden(t, cn, id); err == nil {
		t.Fatal("the move went through")
	}
	_ = os.Chmod(assets, 0o755)
	if task := cn.TaskFiles.Find(id); task == nil || task.Owner != taskmodel.SharedOwner {
		t.Errorf("the task: %+v, want it still in the main space", task)
	}
	if fileText(t, filepath.Join(assets, "scan.png")) != "scan" {
		t.Error("the file left its place")
	}
}

// A start's mend that can't read the task files (the main space's board
// unreadable) leaves a task's files where they are, logged (T9): read as
// "no task", its dialog's record that outlived it would send the main
// space's task's files into alice's own space.
func TestAMendThatCantReadTheTasksLeavesTheirFiles(t *testing.T) {
	t.Parallel()
	cn := taskMoveWiki(t)
	id := "0a1b2c3d-0000-4000-8000-0000000000d1"
	if !cn.ClaimUnsaved(access.AsUser("alice"), id) {
		t.Fatal("alice doesn't claim the id")
	}
	board := cn.TaskFiles.PathIn(taskmodel.SharedOwner, "board", "tasks.json")
	if err := taskfiles.Write(board, []*access.Task{{ID: id, Title: "Sow", List: "board", CreatedAt: "2026-01-02T10:00:00"}}, false); err != nil {
		t.Fatal(err)
	}
	scan := filepath.Join(cn.Cfg.Data, filepath.FromSlash(place.TaskFilesFolder(taskmodel.SharedOwner, id)), "_assets", "scan.png")
	if err := os.MkdirAll(filepath.Dir(scan), 0o755); err != nil || os.WriteFile(scan, []byte("scan"), 0o644) != nil {
		t.Fatal("can't write the task's file")
	}
	modetest.Unreadable(t, board)
	cn.MendTaskFiles()
	if !pagefiles.Exists(scan) {
		t.Error("the task's file left the main space's folder while its task couldn't be read")
	}
	if pagefiles.Exists(filepath.Join(cn.Cfg.Data, filepath.FromSlash(place.TaskFilesFolder(taskmodel.UserOwner("alice"), id)))) {
		t.Error("the main space's task's files went into alice's own space")
	}
}
