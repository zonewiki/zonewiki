package wiki

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/taskmodel"
)

// Closing a task whose closed file can't be written keeps it: the file
// that gains the task (its list's closed.json) is written before the one
// that loses it (its open file), inside one space as between two.
func TestClosingATaskWhoseClosedFileFailsKeepsIt(t *testing.T) {
	wk := taskMoveWiki(t)
	task := newTestTask(t, wk, "alice", "Sow", false, "list", "board")
	if err := os.MkdirAll(wk.TaskFiles.PathIn(taskmodel.SharedOwner, "board", "closed.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	data := JSONObj{}
	data.Set("completed", true)
	if _, err := wk.UpdateTask(AsUser("alice"), task.ID, data, ""); err == nil {
		t.Fatal("closed")
	}
	if inNoFile(wk, task.ID) {
		t.Error("the task is in no file")
	}
}

// A write whose file fails in the space a task enters carries none of the
// task's files there, though the file of the space it leaves was written
// (it took another task in the same write): they stay with the task, in
// the space it is still in, and nobody of the other space sees them.
func TestAFailedMoveCarriesNoFiles(t *testing.T) {
	wk := taskMoveWiki(t)
	garden := taskmodel.GroupOwner("garden")
	if _, err := wk.CreateListOp(AsUser("alice"), "rows", false, false, "garden", ""); err != nil {
		t.Fatal(err)
	}
	a := newTestTask(t, wk, "alice", "Sow", false, "list", "board")
	b := newTestTask(t, wk, "alice", "Reap", false, "list", "garden/rows")
	src := filepath.Join(wk.Cfg.Data, filepath.FromSlash(TaskFilesFolder(taskmodel.SharedOwner, a.ID)))
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "plan.txt"), []byte("plan"), 0o644); err != nil {
		t.Fatal(err)
	}
	// beds' file can't be written, which is seen only when it is: a link
	// to no file.
	beds := wk.TaskFiles.PathIn(garden, "beds", "tasks.json")
	if err := os.MkdirAll(filepath.Dir(beds), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "gone"), beds); err != nil {
		t.Fatal(err)
	}
	wk.TaskFiles.Lock()
	active, closed, err := wk.TaskFiles.ReadForWriteLocked(AsUser("alice"))
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range active {
		switch x.ID {
		case a.ID:
			x.Owner, x.List = garden, "beds"
		case b.ID:
			x.Owner, x.List = taskmodel.SharedOwner, "board"
		}
	}
	err = wk.TaskFiles.WriteBothLocked(AsUser("alice"), active, closed, "Swap")
	wk.TaskFiles.Unlock()
	if err == nil {
		t.Fatal("the write went through")
	}
	if _, err := os.Stat(filepath.Join(src, "plan.txt")); err != nil {
		t.Errorf("the task's file left its space: %v", err)
	}
	dest := filepath.Join(wk.Cfg.Data, filepath.FromSlash(TaskFilesFolder(garden, a.ID)))
	if _, err := os.Stat(dest); err == nil {
		t.Error("the task's files are in the space it didn't enter")
	}
}
