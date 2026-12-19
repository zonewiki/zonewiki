package tasks

import (
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// r7kBadIDs: task ids as a task file edited by hand may store them, none
// a folder's name (place.TaskFolderRE).
var r7kBadIDs = []string{"../../x", "a/b", "", ".", ".."}

// A task whose id is no folder's name keeps no files: asked whether its
// files may go to garden, nothing is looked at, not the page folder x its
// id "../../x" would name nor what lies at spaces/garden/x, which would
// refuse it. (R7k.)
func TestR7kMayCarryTaskFilesLooksAtNoFolderForABadID(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Tasks) {
		storeByHand(t, cn, "x/_assets/a.png", storeText("a page's upload"))
		storeByHand(t, cn, "spaces/garden/x", storeText("in the way"))
		for _, id := range r7kBadIDs {
			task := &access.Task{ID: id, Owner: taskmodel.SharedOwner()}
			if err := cn.MayCarryTaskFiles(task, taskmodel.SpaceOwner("garden"), "beds"); err != nil {
				t.Errorf("MayCarryTaskFiles(%q): %v, want nil: it keeps no files", id, err)
			}
		}
	})
}

// A task stored with the id "../../spaces/yard" goes to garden without
// the space yard's uploads, which its id names: nothing outside
// _tasks/files moves. (R7k.)
func TestR7kAMovedTaskWithABadIDMovesNoSpacesUploads(t *testing.T) {
	t.Parallel()
	cn := taskMoveWiki(t)
	id := "../../spaces/yard"
	board := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "board", "tasks.json")
	if err := taskfiles.Write(board, []*access.Task{{ID: id, Title: "Sow", List: "board", CreatedAt: "2026-01-02T10:00:00"}}, false); err != nil {
		t.Fatal(err)
	}
	upload := filepath.Join(cn.Cfg.Data, "spaces", "yard", "_assets", "a.png")
	storeByHandAt(t, cn, upload, "yard's upload")
	err := moveTask(cn, "alice", id, "garden/beds", "")
	if err != nil {
		err = moveTask(cn, "alice", id, "garden/beds", confirmOf(t, err, "garden/beds"))
	}
	if err != nil {
		t.Fatalf("the move: %v", err)
	}
	if !pagefiles.Exists(upload) {
		t.Error("yard's upload left its folder")
	}
	if pagefiles.Exists(filepath.Join(cn.Cfg.Data, "spaces", "garden", "spaces")) {
		t.Error("yard's uploads went to spaces/garden/spaces/yard")
	}
}

// An id that is no folder's name is never placed: a restore or import
// skips it (TaskFolderElsewhere), a mend finds it no home. (R7k.)
func TestR7kABadIDHasNoTaskFilesFolder(t *testing.T) {
	t.Parallel()
	cn := taskMoveWiki(t)
	for _, id := range r7kBadIDs {
		if !cn.TaskFolderElsewhere(id, taskmodel.SharedOwner()) {
			t.Errorf("TaskFolderElsewhere(%q): false, want true", id)
		}
		task := &access.Task{ID: id, Owner: taskmodel.SpaceOwner("garden")}
		if to, ok := cn.taskFilesHome(id, "_tasks/files/"+id, task); ok || to != "" {
			t.Errorf("taskFilesHome(%q): %q, %v; want none", id, to, ok)
		}
	}
}
