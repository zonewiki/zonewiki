package access

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// taskMoveUnread: m1 moved from main to dev, stopped after dev's part, its old
// copy in main edited by hand; dev's file with m1 unreadable, or where gone
// taken away and another of dev's unreadable: whether dev has m1 can't be told.
// readable makes it as it was.
func taskMoveUnread(t *testing.T, gone bool) (ac *Access, readable func()) {
	t.Helper()
	if ac = taskMove4g1Access(t); gone {
		ac, _ = taskMoveSettledGone(t)
	} else {
		taskMoveGone(t, ac, 1, func() error { return taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moves") })
	}
	taskMoveGoneSub(t, taskMoveSettledFile(ac, "main", "tasks.json"), "Moves", "Edited by hand")
	if gone {
		unread := taskMoveSettledFile(ac, "dev", "closed.json")
		mustDo(t, os.WriteFile(unread, []byte("not a task list"), 0o644))
		return ac, func() { mustDo(t, os.Remove(unread)) }
	}
	unread := taskMoveSettledFile(ac, "dev", "tasks.json")
	was, err := os.ReadFile(unread)
	mustDo(t, err)
	mustDo(t, os.WriteFile(unread, []byte("not a task list"), 0o644))
	return ac, func() { mustDo(t, os.WriteFile(unread, was, 0o644)) }
}

// taskMoveUnreadEdit: s1 in main retitled by bob, who doesn't read dev.
func taskMoveUnreadEdit(ac *Access, title string) error {
	ac.TaskFiles.Lock()
	defer ac.TaskFiles.Unlock()
	active, closed, err := ac.TaskFiles.ReadTaskForWriteLocked(AsUser("bob"), taskmodel.TaskRef{ID: "s1"})
	if err != nil {
		return err
	}
	for _, x := range active {
		if x.ID == "s1" {
			x.Title = title
		}
	}
	return ac.TaskFiles.WriteBothLocked(AsUser("bob"), active, closed, "Edit task")
}

// taskMoveUnreadRefused: bob's write of main's file is refused, the file left
// as it is, and he reads it all the same, m1 not in it.
func taskMoveUnreadRefused(t *testing.T, ac *Access, when string) {
	t.Helper()
	path := taskMoveSettledFile(ac, "main", "tasks.json")
	was, err := os.ReadFile(path)
	mustDo(t, err)
	if err := taskMoveUnreadEdit(ac, "Retitled"); !errors.Is(err, taskfiles.ErrCorrupt) {
		t.Errorf("%s: bob's write: %v, want it refused", when, err)
	}
	if now, err := os.ReadFile(path); err != nil || string(now) != string(was) {
		t.Errorf("%s: main's file %s, %v; want it as it was", when, now, err)
	}
	if got := strings.Join(taskMoveStoppedReads(ac, "bob"), ", "); got != "s1 "+taskmodel.SharedOwner().String()+" Stays" {
		t.Errorf("%s: bob reads %q, want s1 alone", when, got)
	}
}

// While it can't be told whether dev has m1, and no start found it there, a
// write of main's file is refused; once dev's files can be read, or its folder
// is back, it is made and dev's copy is the only one.
func TestTaskMoveUnreadRefusesTheWrite(t *testing.T) {
	for _, started := range []bool{false, true} {
		ac, readable := taskMoveUnread(t, false)
		if started {
			dev, away := filepath.Join(ac.Cfg.Data, "dev"), filepath.Join(t.TempDir(), "dev")
			mustDo(t, os.Rename(dev, away))
			taskMove4g3Start(t, ac)
			taskMoveUnreadRefused(t, ac, "dev away")
			mustDo(t, os.Rename(away, dev))
		}
		taskMoveUnreadRefused(t, ac, "unreadable")
		readable()
		mustDo(t, taskMoveUnreadEdit(ac, "Retitled"))
		if main, dev := taskMove4g1Ids(t, ac, "main/_tasks/tasks.json"), taskMove4g1Ids(t, ac, "dev/_tasks/tasks.json"); main != "s1" || dev != "m1" {
			t.Errorf("main holds %q, dev %q; want m1 in dev alone", main, dev)
		}
	}
}

// Dev's file with m1 is gone and the start couldn't tell what became of it:
// main's copy may be the only one, so the write is refused also once dev can be
// read, until a start settles it: the copy is shown then, the edit in it, and
// the write keeps it.
func TestTaskMoveUnreadKeepsTheOnlyCopy(t *testing.T) {
	ac, readable := taskMoveUnread(t, true)
	taskMove4g3Start(t, ac)
	taskMoveUnreadRefused(t, ac, "unreadable")
	readable()
	taskMoveUnreadRefused(t, ac, "readable, no start yet")
	want := taskmodel.SharedOwner().String() + " Edited by hand"
	taskMoveToldStart(t, ac, "settled", want)
	mustDo(t, taskMoveUnreadEdit(ac, "Retitled"))
	if got := taskMoveGoneM1(ac, "bob"); got != want {
		t.Errorf("written: bob reads m1 as %q, want %q", got, want)
	}
}

// Only main's file is refused: a write of ops's leaves it as it lies, and of
// files rewritten where they lie it alone is named unread.
func TestTaskMoveUnreadRefusesOneFile(t *testing.T) {
	ac, _ := taskMoveUnread(t, false)
	withGroups(t, ac, nil, "alice:dev", "bob:ops")
	ac.SplitStores([]storage.StoreKey{"main", "dev", "ops"})
	storetest.GitOn(t, ac.Store)
	path := taskMoveSettledFile(ac, "main", "tasks.json")
	was, err := os.ReadFile(path)
	mustDo(t, err)
	ac.TaskFiles.Lock()
	defer ac.TaskFiles.Unlock()
	bob := AsUser("bob")
	active, closed, err := ac.TaskFiles.ReadTaskForWriteLocked(bob, taskmodel.TaskRef{ID: "s1"})
	mustDo(t, err)
	ops := taskmodel.SpaceOwner("ops")
	own := &Task{ID: "b1", Title: "Bob's", Owner: ops}
	mustDo(t, ac.TaskFiles.WriteBothLocked(bob, append(active, own), closed, "Add task"))
	if now, err := os.ReadFile(path); err != nil || string(now) != string(was) {
		t.Errorf("main's file %s, %v; want it as it was", now, err)
	}
	files, err := ac.TaskFiles.Files([]Owner{taskmodel.SharedOwner(), ops})
	mustDo(t, err)
	tl, unread, err := ac.TaskFiles.PlanFilesLocked(files, func(_ Owner, x *Task) bool { x.Title += "!"; return true })
	if err != nil || !errors.Is(unread, taskfiles.ErrCorrupt) || !strings.Contains(unread.Error(), path) {
		t.Errorf("the plan: unread %v, %v; want main's file", unread, err)
	}
	if len(tl.Writes) != 1 || !strings.Contains(tl.Writes[0].Rel, "ops") {
		t.Errorf("the plan writes %+v, want ops's file alone", tl.Writes)
	}
}
