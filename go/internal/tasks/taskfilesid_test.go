package tasks

import (
	"encoding/json"
	"path/filepath"
	"strconv"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// r7kBadIDs: task ids as a task file edited by hand may store them, none
// a folder's name (place.TaskFolderRE).
var r7kBadIDs = []string{"../../x", "a/b", "", ".", ".."}

// A task whose id is no folder's name keeps no files: asked whether its
// files may go to garden, nothing is looked at, not the page folder x its
// id "../../x" would name nor what lies at garden/x, which would
// refuse it. (R7k.)
func TestR7kMayCarryTaskFilesLooksAtNoFolderForABadID(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Tasks) {
		accesstest.ByHand(t, cn.Access, "main/x/_assets/a.png", plaintest.TextPtr("a page's upload"))
		accesstest.ByHand(t, cn.Access, "garden/x", plaintest.TextPtr("in the way"))
		for _, id := range r7kBadIDs {
			task := &access.Task{ID: id, Owner: taskmodel.SharedOwner()}
			if err := cn.mayCarryTaskFiles(task.ID, task.Owner, taskmodel.SpaceOwner("garden"), "beds"); err != nil {
				t.Errorf("mayCarryTaskFiles(%q): %v, want nil: it keeps no files", id, err)
			}
		}
	})
}

// A task stored with the id "../files/t-other" goes to garden without the
// uploads of main's task t-other, which its id names from main/_tasks/files
// (and garden's t-other from garden's): nothing but a task's own folder
// moves with it. (R7k.)
func TestR7kAMovedTaskWithABadIDMovesNoSpacesUploads(t *testing.T) {
	t.Parallel()
	cn := taskMoveWiki(t)
	storetest.GitOn(t, cn.Store) // a move across spaces needs history
	id := "../files/t-other"
	board := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "board", "tasks.json")
	if err := taskfiles.Write(board, []*access.Task{{ID: id, Title: "Sow", List: "board", CreatedAt: "2026-01-02T10:00:00"}}, false); err != nil {
		t.Fatal(err)
	}
	upload := filepath.Join(cn.Cfg.Data, "main", "_tasks", "files", "t-other", "_assets", "a.png")
	accesstest.ByHandAt(t, cn.Access, upload, "t-other's upload")
	err := moveTask(cn, "alice", id, "garden/beds", "")
	if err != nil {
		err = moveTask(cn, "alice", id, "garden/beds", sharedtest.ConfirmOf(t, err, "garden/beds"))
	}
	if err != nil {
		t.Fatalf("the move: %v", err)
	}
	if !pagefiles.Exists(upload) {
		t.Error("t-other's upload left its folder")
	}
	if pagefiles.Exists(filepath.Join(cn.Cfg.Data, "garden", "_tasks", "files", "t-other")) {
		t.Error("t-other's upload went to garden's t-other")
	}
}

// An id that is no folder's name takes up no folder (TaskFolderElsewhere
// false). (R7k.)
func TestR7kABadIDHasNoTaskFilesFolder(t *testing.T) {
	t.Parallel()
	cn := taskMoveWiki(t)
	for _, id := range r7kBadIDs {
		if cn.TaskFolderElsewhere(id, taskmodel.SharedOwner()) {
			t.Errorf("TaskFolderElsewhere(%q): true, want false", id)
		}
	}
}

// A task whose id was written by hand and names no folder ("_note1", "-a")
// is imported under a new id, one its files' folder can be named by.
// (R7k, review M1; R7d.)
func TestR7kAnImportGivesATaskWhoseIDNamesNoFolderANewOne(t *testing.T) {
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	for _, id := range []string{"_note1", "-a"} {
		file := json.RawMessage(`[{"id": "` + id + `", "title": "Milk"}]`)
		got, err := cn.ImportTasksOp(ph, access.AsUser("alice"), file, "shop", "", "", "")
		if err != nil || len(got.IDs) != 1 || !place.TaskFolderRE.MatchString(got.IDs[0]) || openByID(cn, "alice")[got.IDs[0]] == nil {
			t.Errorf("the import of %q: %+v, %v; want it here under an id a folder may have", id, got, err)
		}
	}
}

// spawned_from names no folder: a snapshot keeps it as a file written by
// hand may have it (as a comment's id), not only as a folder's name.
// (R7d.)
func TestR7dSnapshotKeepsAHandMadeSpawnedFrom(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	for from, want := range map[string]string{"_note1": "_note1", "-a": "-a", "t1": "t1", "../x": "", "a b": ""} {
		got := cn.sanitizeSnapshot(jsonobj.Obj{"title": json.RawMessage(`"Milk"`), "spawned_from": json.RawMessage(strconv.Quote(from))})
		if got == nil || got.SpawnedFrom != want {
			t.Errorf("spawned_from %q: %+v; want %q", from, got, want)
		}
	}
}
