package tasks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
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
		storeByHand(t, cn, "main/x/_assets/a.png", storeText("a page's upload"))
		storeByHand(t, cn, "garden/x", storeText("in the way"))
		for _, id := range r7kBadIDs {
			task := &access.Task{ID: id, Owner: taskmodel.SharedOwner()}
			if err := cn.mayCarryTaskFiles(task, taskmodel.SpaceOwner("garden"), "beds"); err != nil {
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
	storeByHandAt(t, cn, upload, "t-other's upload")
	err := moveTask(cn, "alice", id, "garden/beds", "")
	if err != nil {
		err = moveTask(cn, "alice", id, "garden/beds", confirmOf(t, err, "garden/beds"))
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

// An id that is no folder's name takes up no folder, so a restore puts
// its task back (TaskFolderElsewhere false), and a mend finds its files
// no home. (R7k.)
func TestR7kABadIDHasNoTaskFilesFolder(t *testing.T) {
	t.Parallel()
	cn := taskMoveWiki(t)
	for _, id := range r7kBadIDs {
		if cn.TaskFolderElsewhere(id, taskmodel.SharedOwner()) {
			t.Errorf("TaskFolderElsewhere(%q): true, want false", id)
		}
		task := &access.Task{ID: id, Owner: taskmodel.SpaceOwner("garden")}
		if to, ok := cn.taskFilesHome(id, "_tasks/files/"+id, task); ok || to != "" {
			t.Errorf("taskFilesHome(%q): %q, %v; want none", id, to, ok)
		}
	}
}

// The undo of a delete puts back a task whose id a task file kept but no
// folder is named by ("_note1", "-a", edited by hand): it isn't skipped,
// and comes back under a new id, as a snapshot's id is a task's id only
// where its files' folder could be named so (tasklogic.SnapshotIDRE is
// place.TaskFolderRE: one rule). (R7k, review M1; R7d.)
func TestR7kARestoreBringsBackATaskWhoseIDNamesNoFolder(t *testing.T) {
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	for _, id := range []string{"_note1", "-a"} {
		snap := []json.RawMessage{json.RawMessage(`{"id": "` + id + `", "title": "Milk", "list": "shop"}`)}
		restored, err := cn.RestoreTasksOp(ph, access.AsUser("alice"), snap)
		if err != nil || len(restored) != 1 || restored[0].Title != "Milk" || !place.TaskFolderRE.MatchString(restored[0].ID) {
			t.Fatalf("the restore of %q: %v, %v; want it back under an id a folder may have", id, restored, err)
		}
		// The undo repeated (a second click, a resent request) finds it
		// back already: nothing is restored twice.
		if again, err := cn.RestoreTasksOp(ph, access.AsUser("alice"), snap); err != nil || len(again) != 0 {
			t.Errorf("the restore of %q again: %v, %v; want nothing restored", id, again, err)
		}
	}
	if open := openByID(cn, "alice"); len(open) != 2 {
		t.Errorf("alice's open tasks after the undos: %d; want the two once each", len(open))
	}
}

// A dialog's files (no task has the id, its uploader's record kept) found
// in the main space's folder belong in their uploader's own; an id no
// folder is named by, recorded all the same, finds no home: nothing of a
// folder it would name is moved. (R7k.)
func TestR7kADialogsFilesHomeNeedsAFolderID(t *testing.T) {
	t.Parallel()
	cn := taskMoveWiki(t)
	at := cn.Now().Format("2006-01-02T15:04")
	records := `{"t-dialog": {"by": "alice", "at": "` + at + `"}, "../../x": {"by": "alice", "at": "` + at + `"}}`
	if err := os.MkdirAll(filepath.Dir(cn.StatePath("unsaved-files.json")), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cn.StatePath("unsaved-files.json"), []byte(records), 0o600); err != nil {
		t.Fatal(err)
	}
	main := layouttest.TaskFiles(layouttest.Main, "t-dialog")
	if to, ok := cn.taskFilesHome("t-dialog", main, nil); !ok || to != layouttest.TaskFiles(layouttest.Own("alice"), "t-dialog") {
		t.Errorf("the dialog's files: %q, %v; want alice's own folder", to, ok)
	}
	if to, ok := cn.taskFilesHome("../../x", "main/x", nil); ok || to != "" {
		t.Errorf("the dialog's files of an id no folder is named by: %q, %v; want none", to, ok)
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
