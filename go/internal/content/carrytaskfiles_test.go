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
	storeByHandAt(t, cn, put, "scan")
	return cn, id, folder
}

// carryToGarden: the task id moved to garden/beds by alice, confirmed.
func carryToGarden(t *testing.T, cn *Content, id string) error {
	t.Helper()
	return moveTask(cn, "alice", id, "garden/beds", confirmOf(t, moveTask(cn, "alice", id, "garden/beds", ""), "garden/beds"))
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
