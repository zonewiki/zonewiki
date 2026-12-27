package tasks

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// foldersNamesNoFile: err, a carry refused for what is in the way, names
// the task's folder there, never an uploaded file, whose name is content
// (sharing mode).
func foldersNamesNoFile(t *testing.T, err error, folder string) {
	t.Helper()
	if want := msgTaskFilesStay.With("beds", folder).String(); err == nil || err.Error() != want {
		t.Errorf("%v, want %q", err, want)
	}
}

// A task's files don't go where a file lies in the place of a folder they
// need; with nothing in the way they may.
func TestACarryOntoAFileWhereAFolderGoesIsRefusedOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Tasks) {
		task := &access.Task{ID: foldersTaskID, Owner: taskmodel.SharedOwner()}
		garden := taskmodel.SpaceOwner("garden")
		accesstest.ByHand(t, cn.Access, layouttest.Uploads(layouttest.TaskFiles(place.OwnerFolder(task.Owner), task.ID), "scan.png"), plaintest.TextPtr("scan"))
		if err := cn.mayCarryTaskFiles(task.ID, task.Owner, garden, "beds"); err != nil {
			t.Fatalf("nothing in the way: %v", err)
		}
		accesstest.ByHand(t, cn.Access, layouttest.Uploads(layouttest.TaskFiles(place.OwnerFolder(garden), task.ID)), plaintest.TextPtr("in the way"))
		err := cn.mayCarryTaskFiles(task.ID, task.Owner, garden, "beds")
		if !foldersRefused(err, refusal.RefusedConflict) {
			t.Errorf("a file where their folder goes: %v, want refused", err)
		}
		foldersNamesNoFile(t, err, layouttest.TaskFiles(place.OwnerFolder(garden), task.ID))
	})
}

// A task's files don't go where a folder lies in the place of a file
// they carry (docs/spec/tasks.md: no file where a file goes).
func TestACarryOntoAFolderWhereAFileGoesIsRefusedOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Tasks) {
		task := &access.Task{ID: foldersTaskID, Owner: taskmodel.SharedOwner()}
		garden := taskmodel.SpaceOwner("garden")
		accesstest.ByHand(t, cn.Access, layouttest.Uploads(layouttest.TaskFiles(place.OwnerFolder(task.Owner), task.ID), "scan.png"), plaintest.TextPtr("scan"))
		accesstest.ByHand(t, cn.Access, layouttest.Uploads(layouttest.TaskFiles(place.OwnerFolder(garden), task.ID), "scan.png", "inner"), plaintest.TextPtr("in the way"))
		err := cn.mayCarryTaskFiles(task.ID, task.Owner, garden, "beds")
		if !foldersRefused(err, refusal.RefusedConflict) {
			t.Errorf("a folder where their file goes: %v, want refused", err)
		}
		foldersNamesNoFile(t, err, layouttest.TaskFiles(place.OwnerFolder(garden), task.ID))
	})
}

// A private task isn't shared where a file lies in the place of its files'
// folder: refused in Zonewiki's words, and still private, as it was.
func TestASharedTaskWhoseFilesCantGoStaysPrivateOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Tasks) {
		alice, garden := access.AsUser("alice"), taskmodel.SpaceOwner("garden")
		ph := sharedtest.HoldPages(t, cn)
		beds, err := cn.CreateListOp(ph, alice, "beds", false, false, "garden", "")
		if err != nil {
			t.Fatal(err)
		}
		task := newTestTask(t, ph, cn, "alice", "Hers", true)
		accesstest.ByHand(t, cn.Access, layouttest.Uploads(layouttest.TaskFiles(place.OwnerFolder(task.Owner), task.ID), "scan.png"), plaintest.TextPtr("scan"))
		inTheWay := layouttest.Uploads(layouttest.TaskFiles(place.OwnerFolder(garden), task.ID))
		accesstest.ByHand(t, cn.Access, inTheWay, plaintest.TextPtr("in the way"))
		stored := func() string {
			t.Helper()
			open, err := cn.TaskFiles.ReadOpenStrict(alice)
			if err != nil {
				t.Fatal(err)
			}
			text, err := taskmodel.Encode(open)
			if err != nil {
				t.Fatal(err)
			}
			return text + open[0].Owner.String()
		}
		before := stored()
		yes := beds + "#" + sharedtest.AskDigest(t, moveTask(cn, "alice", task.ID, beds, ""))
		err = moveTask(cn, "alice", task.ID, beds, yes)
		if want := refusal.RefuseAs(refusal.RefusedConflict, msgTaskFilesStay, "beds", layouttest.TaskFiles(place.OwnerFolder(garden), task.ID)); !foldersRefused(err, refusal.RefusedConflict) || err.Error() != want.Error() {
			t.Errorf("shared with a file in the way: %v, want %v", err, want)
		}
		if after := stored(); after != before {
			t.Errorf("the task refused is now\n%s\nwas\n%s", after, before)
		}
	})
}

// The files a new task's dialog was given wait in their uploader's own
// space: the task isn't made where they can't go to its list's, refused in
// the words of a task that is there, before anything is written; with
// nothing in the way they go with it.
func TestANewTaskWhoseFilesCantGoIsRefusedOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Tasks) {
		alice, garden := access.AsUser("alice"), taskmodel.SpaceOwner("garden")
		beds, err := cn.CreateListOp(sharedtest.HoldPages(t, cn), alice, "beds", false, false, "garden", "")
		if err != nil {
			t.Fatal(err)
		}
		if !cn.ClaimUnsaved(alice, foldersTaskID) {
			t.Fatal("the dialog's id isn't alice's to put files under")
		}
		waiting := layouttest.TaskUpload(layouttest.Own("alice"), foldersTaskID, "scan.png")
		accesstest.ByHand(t, cn.Access, waiting, plaintest.TextPtr("scan"))
		inTheWay := layouttest.TaskUpload(place.OwnerFolder(garden), foldersTaskID)
		accesstest.ByHand(t, cn.Access, inTheWay, plaintest.TextPtr("in the way"))
		storetest.GitOn(t, cn.Store, "garden", "~/alice/home")
		create := func() error {
			data := jsonobj.Obj{}
			data.Set("title", "Dig")
			data.Set("list", beds)
			data.Set("id", foldersTaskID)
			_, err := cn.CreateTask(alice, data, "Create")
			return err
		}
		want := refusal.RefuseAs(refusal.RefusedConflict, msgTaskFilesStay, "beds", layouttest.TaskFiles(place.OwnerFolder(garden), foldersTaskID))
		if err := create(); !foldersRefused(err, refusal.RefusedConflict) || err.Error() != want.Error() {
			t.Errorf("made with a file in the way: %v, want %v", err, want)
		}
		if open, err := cn.TaskFiles.ReadOpenStrict(alice); err != nil || len(open) != 0 || !cn.OwnUnsaved(alice, foldersTaskID) {
			t.Errorf("after the refusal: tasks %v, %v; want none and the files still the dialog's", open, err)
		}
		accesstest.ByHand(t, cn.Access, inTheWay, nil)
		if err := create(); err != nil {
			t.Errorf("nothing in the way: %v", err)
		}
		if _, there := accesstest.Read(cn.Access, layouttest.TaskUpload(place.OwnerFolder(garden), foldersTaskID, "scan.png")); !there {
			t.Error("made without its file")
		}
		if _, there := accesstest.Read(cn.Access, waiting); there {
			t.Error("its file still waits in alice's space")
		}
	})
}

// An id whose files lie in another space's folder is taken there.
func TestATaskFolderInAnotherSpaceIsSeenOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Tasks) {
		if cn.TaskFolderElsewhere(foldersTaskID, taskmodel.SharedOwner()) {
			t.Fatal("no files anywhere, yet elsewhere")
		}
		accesstest.ByHand(t, cn.Access, layouttest.Uploads(layouttest.TaskFiles(place.OwnerFolder(taskmodel.SpaceOwner("garden")), foldersTaskID), "x.png"), plaintest.TextPtr("x"))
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
		if !storetest.KeptWhole() {
			storetest.GitOn(t, cn.Store)
		} else {
			cn.Cfg.Caps.History = true
		}
		path := cn.TaskFiles.OpenPath(taskmodel.SharedOwner())
		rel, _ := cn.WikiRel(path)
		accesstest.ByHand(t, cn.Access, rel, plaintest.TextPtr(`[{"id":"`+foldersTaskID+`","title":"Water the beds"}]`+"\n"))
		if !storetest.KeptWhole() {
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
