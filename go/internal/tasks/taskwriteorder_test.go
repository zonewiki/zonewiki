package tasks

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// Closing a task whose closed file can't be written keeps it: the file
// that gains the task (its list's closed.json) is written before the one
// that loses it (its open file), inside one space as between two.
func TestClosingATaskWhoseClosedFileFailsKeepsIt(t *testing.T) {
	storetest.OnDiskOnly(t, "a write made to fail part way by a file or folder in its way on disk")
	t.Parallel()
	cn := taskMoveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	task := newTestTask(t, ph, cn, "alice", "Sow", false, "list", "board")
	if err := os.MkdirAll(cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "board", "closed.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	data := jsonobj.Obj{}
	data.Set("completed", true)
	if _, err := cn.UpdateTask(access.AsUser("alice"), task.ID, data, ""); err == nil {
		t.Fatal("closed")
	}
	if inNoFile(cn, task.ID) {
		t.Error("the task is in no file")
	}
}

// A write whose file fails in the space a task enters carries none of the
// task's files there, though the file of the space it leaves was written
// (it took another task in the same write): they stay with the task, in
// the space it is still in, and nobody of the other space sees them.
func TestAFailedMoveCarriesNoFiles(t *testing.T) {
	storetest.OnDiskOnly(t, "a write made to fail part way by a file or folder in its way on disk")
	t.Parallel()
	cn := taskMoveWiki(t)
	garden := taskmodel.SpaceOwner("garden")
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "rows", false, false, "garden", ""); err != nil {
		t.Fatal(err)
	}
	a := newTestTask(t, ph, cn, "alice", "Sow", false, "list", "board")
	b := newTestTask(t, ph, cn, "alice", "Reap", false, "list", "garden/rows")
	src := filepath.Join(cn.Cfg.Data, filepath.FromSlash(layouttest.TaskFiles(place.OwnerFolder(taskmodel.SharedOwner()), a.ID)))
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "plan.txt"), []byte("plan"), 0o644); err != nil {
		t.Fatal(err)
	}
	// beds' file can't be written, which is seen only when it is: a file
	// where its list's folder would be (no folder to read a file in, none
	// to write one in). A link is seen by the read already: the store reads
	// through none.
	beds := filepath.Dir(cn.TaskFiles.PathIn(garden, "beds", "tasks.json"))
	if err := os.MkdirAll(filepath.Dir(beds), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(beds, []byte("not a folder"), 0o644); err != nil {
		t.Fatal(err)
	}
	cn.TaskFiles.Lock()
	active, closed, err := cn.TaskFiles.ReadForWriteLocked(access.AsUser("alice"))
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range active {
		switch x.ID {
		case a.ID:
			x.Owner, x.List = garden, "beds"
		case b.ID:
			x.Owner, x.List = taskmodel.SharedOwner(), "board"
		}
	}
	err = cn.TaskFiles.WriteBothLocked(access.AsUser("alice"), active, closed, "Swap")
	cn.TaskFiles.Unlock()
	if err == nil {
		t.Fatal("the write went through")
	}
	if _, err := os.Stat(filepath.Join(src, "plan.txt")); err != nil {
		t.Errorf("the task's file left its space: %v", err)
	}
	dest := filepath.Join(cn.Cfg.Data, filepath.FromSlash(layouttest.TaskFiles(place.OwnerFolder(garden), a.ID)))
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
		cn := taskMoveWiki(t)
		ph := sharedtest.HoldPages(t, cn)
		task := newTestTask(t, ph, cn, "alice", "Sow", false, "list", "board")
		open := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "board", "tasks.json")
		closed := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "board", "closed.json")
		tasks, err := cn.TaskFiles.ReadStrict(open)
		if err != nil || len(tasks) != 1 {
			t.Fatalf("open: %v %v", tasks, err)
		}
		was := tasks[0]
		shut := was.Clone()
		shut.ClosedAt = cn.Timestamp()
		cn.LogEvent(shut, "alice", "done", "", "")
		if !closedNewer {
			// Reopened: the open copy is the newer one.
			was = shut.Clone()
			was.ClosedAt = ""
			cn.LogEvent(was, "alice", "reopened", "", "")
			storeTasksByHand(t, cn, open, was)
		}
		storeTasksByHand(t, cn, closed, shut)
		n, openShown := 0, false
		all, _ := cn.TaskFiles.All(access.AsUser("alice"))
		for _, x := range all {
			if x.ID == task.ID {
				n++
				openShown = x.IsOpen()
			}
		}
		if n != 1 || openShown == closedNewer {
			t.Errorf("closed newer %v: shown %d times, open %v", closedNewer, n, openShown)
		}
		inOpen := false
		for _, x := range cn.TaskFiles.Open(access.AsUser("alice")) {
			inOpen = inOpen || x.ID == task.ID
		}
		if inOpen == closedNewer {
			t.Errorf("closed newer %v: among the open ones %v", closedNewer, inOpen)
		}
		data := jsonobj.Obj{}
		data.Set("title", "Sow beans")
		if _, err := cn.UpdateTask(access.AsUser("alice"), task.ID, data, ""); err != nil {
			t.Fatal(err)
		}
		a, _ := cn.TaskFiles.ReadStrict(open)
		c, _ := cn.TaskFiles.ReadStrict(closed)
		if len(a)+len(c) != 1 || closedNewer != (len(c) == 1) {
			t.Errorf("closed newer %v: after a write open %d, closed %d", closedNewer, len(a), len(c))
		}
	}
}

// A move whose task files can't be written, failing before any is (here
// the main space's, written first, where something is in the way), leaves
// the task where it was.
func TestAMoveThatFailsLeavesTheTask(t *testing.T) {
	storetest.OnDiskOnly(t, "a write made to fail part way by a file or folder in its way on disk")
	t.Parallel()
	cn := taskMoveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	task := newTestTask(t, ph, cn, "alice", "Sow", false, "list", "garden/beds")
	later := filepath.Dir(cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "later", "tasks.json"))
	if err := os.MkdirAll(filepath.Dir(later), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(later, []byte("in the way"), 0o644); err != nil {
		t.Fatal(err)
	}
	asked := moveTask(cn, "alice", task.ID, "later", "")
	if err := moveTask(cn, "alice", task.ID, "later", sharedtest.ConfirmOf(t, asked, "later")); err == nil {
		t.Fatal("the move went through")
	}
	if got := openByID(cn, "alice")[task.ID]; got == nil || got.List != "beds" {
		t.Errorf("the task left garden/beds: %+v", got)
	}
}

// blockList: something in the way of the list's folder of owner, so the
// write of its file fails.
func blockList(t *testing.T, cn *Tasks, owner access.Owner, list string) {
	t.Helper()
	dir := filepath.Dir(cn.TaskFiles.PathIn(owner, list, "tasks.json"))
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("in the way"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A move whose file in the space it enters fails loses no task, the main
// space's files written first or not: the files of the spaces that gain a
// task are written before those of the spaces that lose one, so the task
// is still in the space it left. An open task, a closed one, a list moved
// whole.
func TestAMoveWhoseTargetFailsLosesNoTask(t *testing.T) {
	storetest.OnDiskOnly(t, "a write made to fail part way by a file or folder in its way on disk")
	t.Parallel()
	garden := taskmodel.SpaceOwner("garden")
	for _, c := range []struct {
		name   string
		closed bool
		move   func(t *testing.T, ph shared.PagesHeld, cn *Tasks, id string) error
	}{
		{"an open task", false, func(t *testing.T, ph shared.PagesHeld, cn *Tasks, id string) error {
			return moveTask(cn, "alice", id, "garden/beds", sharedtest.ConfirmOf(t, moveTask(cn, "alice", id, "garden/beds", ""), "garden/beds"))
		}},
		{"a closed task", true, func(t *testing.T, ph shared.PagesHeld, cn *Tasks, id string) error {
			return moveTask(cn, "alice", id, "garden/beds", sharedtest.ConfirmOf(t, moveTask(cn, "alice", id, "garden/beds", ""), "garden/beds"))
		}},
		{"a list moved whole", false, func(t *testing.T, ph shared.PagesHeld, cn *Tasks, id string) error {
			_, err := cn.SetListPlaceOp(ph, access.AsUser("alice"), "board", "garden", "", "")
			_, err = cn.SetListPlaceOp(ph, access.AsUser("alice"), "board", "garden", sharedtest.AskDigest(t, err), "")
			return err
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			cn := taskMoveWiki(t)
			storetest.GitOn(t, cn.Store)
			ph := sharedtest.HoldPages(t, cn)
			task := newTestTask(t, ph, cn, "alice", "Sow", false, "list", "board")
			if c.closed {
				data := jsonobj.Obj{}
				data.Set("completed", true)
				if _, err := cn.UpdateTask(access.AsUser("alice"), task.ID, data, ""); err != nil {
					t.Fatal(err)
				}
			}
			to := "beds"
			if c.name == "a list moved whole" {
				to = "board"
			}
			blockList(t, cn, garden, to)
			if err := c.move(t, ph, cn, task.ID); err == nil {
				t.Fatal("the move went through")
			}
			cn.TaskFiles.Lock()
			ids, err := cn.TaskFiles.IDsLocked()
			cn.TaskFiles.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			if !ids[strings.ToLower(task.ID)] {
				t.Error("the task is in no space's files")
			}
		})
	}
}

// inNoFile: the task id is in no space's task files, of those that can be
// read (a file a test put a folder in the way of can't).
func inNoFile(cn *Tasks, id string) bool {
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	return !slices.ContainsFunc(cn.TaskFiles.EveryLocked(), func(t *access.Task) bool { return strings.EqualFold(t.ID, id) })
}

// A write that fails part way loses no task, whatever file of whichever
// space fails: a task closed in an earlier month (kept in its month's
// file) whose move's target fails; two tasks that swap spaces in one
// write, where every space both gains and loses one.
func TestAWriteThatFailsPartWayLosesNoTask(t *testing.T) {
	storetest.OnDiskOnly(t, "a write made to fail part way by a file or folder in its way on disk")
	t.Parallel()
	garden := taskmodel.SpaceOwner("garden")
	t.Run("an archived task", func(t *testing.T) {
		cn := taskMoveWiki(t)
		ph := sharedtest.HoldPages(t, cn)
		task := newTestTask(t, ph, cn, "alice", "Sow", false, "list", "board")
		data := jsonobj.Obj{}
		data.Set("completed", true)
		if _, err := cn.UpdateTask(access.AsUser("alice"), task.ID, data, ""); err != nil {
			t.Fatal(err)
		}
		closed := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "board", "closed.json")
		tasks, err := cn.TaskFiles.ReadStrict(closed)
		if err != nil || len(tasks) != 1 {
			t.Fatalf("closed: %v %v", tasks, err)
		}
		tasks[0].ClosedAt = "2020-01-05T10:00:00"
		if err := taskfiles.Write(cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "board", "closed-2020-01.json"), tasks, false); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(closed); err != nil {
			t.Fatal(err)
		}
		blockList(t, cn, garden, "beds")
		if err := moveTask(cn, "alice", task.ID, "garden/beds", sharedtest.ConfirmOf(t, moveTask(cn, "alice", task.ID, "garden/beds", ""), "garden/beds")); err == nil {
			t.Fatal("the move went through")
		}
		if inNoFile(cn, task.ID) {
			t.Error("the task is in no space's files")
		}
	})
	t.Run("two tasks swap spaces", func(t *testing.T) {
		cn := taskMoveWiki(t)
		ph := sharedtest.HoldPages(t, cn)
		if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "rows", false, false, "garden", ""); err != nil {
			t.Fatal(err)
		}
		a := newTestTask(t, ph, cn, "alice", "Sow", false, "list", "board")
		b := newTestTask(t, ph, cn, "alice", "Reap", false, "list", "garden/beds")
		blockList(t, cn, garden, "rows")
		cn.TaskFiles.Lock()
		active, closed, err := cn.TaskFiles.ReadForWriteLocked(access.AsUser("alice"))
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range active {
			switch x.ID {
			case a.ID:
				x.Owner, x.List = garden, "rows"
			case b.ID:
				x.Owner, x.List = taskmodel.SharedOwner(), "board"
			}
		}
		err = cn.TaskFiles.WriteBothLocked(access.AsUser("alice"), active, closed, "Swap")
		cn.TaskFiles.Unlock()
		if err == nil {
			t.Fatal("the write went through")
		}
		for _, x := range []*access.Task{a, b} {
			if inNoFile(cn, x.ID) {
				t.Errorf("%s is in no space's files", x.Title)
			}
		}
	})
}
