package wiki

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// Closing a task whose closed file can't be written keeps it: the file
// that gains the task (its list's closed.json) is written before the one
// that loses it (its open file), inside one space as between two.
func TestClosingATaskWhoseClosedFileFailsKeepsIt(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	wk := taskMoveWiki(t)
	garden := taskmodel.SpaceOwner("garden")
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

// A task in its open file and its closed file at once (a write that
// stopped between them) is one task to every reader, in its newer state,
// and the next write of it leaves it in one file.
func TestATaskInItsOpenAndClosedFileIsOneTask(t *testing.T) {
	t.Parallel()
	for _, closedNewer := range []bool{true, false} {
		wk := taskMoveWiki(t)
		task := newTestTask(t, wk, "alice", "Sow", false, "list", "board")
		open := wk.TaskFiles.PathIn(taskmodel.SharedOwner, "board", "tasks.json")
		closed := wk.TaskFiles.PathIn(taskmodel.SharedOwner, "board", "closed.json")
		tasks, err := taskfiles.ReadStrict(open)
		if err != nil || len(tasks) != 1 {
			t.Fatalf("open: %v %v", tasks, err)
		}
		was := tasks[0]
		shut := was.Clone()
		shut.ClosedAt = wk.Timestamp()
		wk.LogEvent(shut, "alice", "done", "", "")
		if !closedNewer {
			// Reopened: the open copy is the newer one.
			was = shut.Clone()
			was.ClosedAt = ""
			wk.LogEvent(was, "alice", "reopened", "", "")
			if err := taskfiles.Write(open, []*Task{was}); err != nil {
				t.Fatal(err)
			}
		}
		if err := taskfiles.Write(closed, []*Task{shut}); err != nil {
			t.Fatal(err)
		}
		n, openShown := 0, false
		for _, x := range wk.TaskFiles.All(AsUser("alice")) {
			if x.ID == task.ID {
				n++
				openShown = x.IsOpen()
			}
		}
		if n != 1 || openShown == closedNewer {
			t.Errorf("closed newer %v: shown %d times, open %v", closedNewer, n, openShown)
		}
		inOpen := false
		for _, x := range wk.TaskFiles.Open(AsUser("alice")) {
			inOpen = inOpen || x.ID == task.ID
		}
		if inOpen == closedNewer {
			t.Errorf("closed newer %v: among the open ones %v", closedNewer, inOpen)
		}
		data := JSONObj{}
		data.Set("title", "Sow beans")
		if _, err := wk.UpdateTask(AsUser("alice"), task.ID, data, ""); err != nil {
			t.Fatal(err)
		}
		a, _ := taskfiles.ReadStrict(open)
		c, _ := taskfiles.ReadStrict(closed)
		if len(a)+len(c) != 1 || closedNewer != (len(c) == 1) {
			t.Errorf("closed newer %v: after a write open %d, closed %d", closedNewer, len(a), len(c))
		}
	}
}
