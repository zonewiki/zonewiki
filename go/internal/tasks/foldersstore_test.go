package tasks

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// A task's files don't go where a file lies in the place of a folder they
// need; with nothing in the way they may.
func TestACarryOntoAFileWhereAFolderGoesIsRefusedOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Tasks) {
		task := &access.Task{ID: foldersTaskID, Owner: taskmodel.SharedOwner()}
		garden := taskmodel.SpaceOwner("garden")
		storeByHand(t, cn, layouttest.Uploads(layouttest.TaskFiles(place.SpaceStores.OwnerFolder(task.Owner), task.ID), "scan.png"), storeText("scan"))
		if err := cn.MayCarryTaskFiles(task, garden, "beds"); err != nil {
			t.Fatalf("nothing in the way: %v", err)
		}
		storeByHand(t, cn, layouttest.Uploads(layouttest.TaskFiles(place.SpaceStores.OwnerFolder(garden), task.ID)), storeText("in the way"))
		if err := cn.MayCarryTaskFiles(task, garden, "beds"); !foldersRefused(err, refusal.RefusedConflict) {
			t.Errorf("a file where their folder goes: %v, want refused", err)
		}
	})
}

// A task's files don't go where a folder lies in the place of a file
// they carry (docs/spec/tasks.md: no file where a file goes).
func TestACarryOntoAFolderWhereAFileGoesIsRefusedOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Tasks) {
		task := &access.Task{ID: foldersTaskID, Owner: taskmodel.SharedOwner()}
		garden := taskmodel.SpaceOwner("garden")
		storeByHand(t, cn, layouttest.Uploads(layouttest.TaskFiles(place.SpaceStores.OwnerFolder(task.Owner), task.ID), "scan.png"), storeText("scan"))
		storeByHand(t, cn, layouttest.Uploads(layouttest.TaskFiles(place.SpaceStores.OwnerFolder(garden), task.ID), "scan.png", "inner"), storeText("in the way"))
		if err := cn.MayCarryTaskFiles(task, garden, "beds"); !foldersRefused(err, refusal.RefusedConflict) {
			t.Errorf("a folder where their file goes: %v, want refused", err)
		}
	})
}

// An id whose files lie in another space's folder is taken there.
func TestATaskFolderInAnotherSpaceIsSeenOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Tasks) {
		if cn.TaskFolderElsewhere(foldersTaskID, taskmodel.SharedOwner()) {
			t.Fatal("no files anywhere, yet elsewhere")
		}
		storeByHand(t, cn, layouttest.Uploads(layouttest.TaskFiles(place.SpaceStores.OwnerFolder(taskmodel.SpaceOwner("garden")), foldersTaskID), "x.png"), storeText("x"))
		if !cn.TaskFolderElsewhere(foldersTaskID, taskmodel.SharedOwner()) {
			t.Error("its files in garden's folder aren't seen")
		}
		if cn.TaskFolderElsewhere(foldersTaskID, taskmodel.SpaceOwner("garden")) {
			t.Error("garden's own folder counts as elsewhere")
		}
	})
}

// A start takes the task files as checked only with git's repository
// there: on a store without one taskDirs is never asked (tasksUnchecked
// answers every store before it).
func TestTasksAreNeverCheckedWithoutARepositoryOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Tasks) {
		cn.Cfg.Caps.History = true
		p := cn.TasksCheckedPath()
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(TasksCheckedMark(map[storage.StoreKey]storage.Version{"": "0123456789abcdef0123456789abcdef01234567"})), 0o666); err != nil {
			t.Fatal(err)
		}
		if tasksAllChecked(cn) {
			t.Error("checked without a repository")
		}
	})
}

// What a task file holds otherwise than the newest version is read from
// the store: a file as that version has it changed no task.
func TestATaskFilesChangeIsReadOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Tasks) {
		if store.OpenerInUse() == nil {
			storetest.GitOn(t, cn.Store)
		} else {
			cn.Cfg.Caps.History = true
		}
		path := cn.TaskFiles.OpenPath(taskmodel.SharedOwner())
		rel, _ := cn.WikiRel(path)
		storeByHand(t, cn, rel, storeText(`[{"id":"`+foldersTaskID+`","title":"Water the beds"}]`+"\n"))
		if store.OpenerInUse() == nil {
			for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "By hand"}} {
				if r := storetest.GitIn(t, cn.Store, "main", args...); r.Code != 0 {
					t.Fatal(r.Stderr)
				}
			}
		}
		if ids, err := cn.taskFileChangedIDs(path); err != nil || len(ids) != 0 {
			t.Errorf("a file as the newest version has it: changed %v, %v", ids, err)
		}
	})
}
