package tasks

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// The tasks every case below starts from, by title: in the main space's
// board two open ones, one closed this month and one closed in January
// 2020 (in its archive); in garden's beds one; in alice's own list one.
// Each has a comment and a file of its own (an upload, in its space's
// _tasks/files/<id>/_assets/).
var partTitles = []string{"Sow", "Reap", "Weed", "Rake", "Dig", "Mend"}

// partContent: taskMoveWiki with history (a move across spaces needs it)
// and partTitles' tasks; their ids by title.
func partContent(t *testing.T) (*Tasks, map[string]string) {
	t.Helper()
	cn := taskMoveWiki(t)
	storetest.GitOn(t, cn.Store)
	ids := map[string]string{}
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		for _, c := range []struct{ title, list string }{
			{"Sow", "board"}, {"Reap", "board"}, {"Weed", "board"}, {"Rake", "board"}, {"Dig", "garden/beds"}, {"Mend", ownList(t, ph, cn, "alice")},
		} {
			ids[c.title] = newTestTask(t, ph, cn, "alice", c.title, false, "list", c.list).ID
			if _, err := cn.AddComment(access.AsUser("alice"), ids[c.title], "About "+c.title, "Comment"); err != nil {
				t.Fatal(err)
			}
		}
	})
	partComplete(t, cn, ids["Rake"], true)
	// Rake into its month's archive, as a write files a task closed then.
	closed := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "board", "closed.json")
	tasks, err := cn.TaskFiles.ReadStrict(closed)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("closed: %v %v", tasks, err)
	}
	tasks[0].ClosedAt = "2020-01-05T10:00:00"
	storeTasksByHand(t, cn, cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "board", "closed-2020-01.json"), tasks...)
	accesstest.ByHand(t, cn.Access, accesstest.Rel(cn.Access, closed), nil)
	partComplete(t, cn, ids["Weed"], true)
	cn.TaskFiles.Lock()
	all := cn.TaskFiles.EveryLocked()
	cn.TaskFiles.Unlock()
	for _, x := range all {
		dir := filepath.Join(cn.Cfg.Data, filepath.FromSlash(layouttest.Uploads(layouttest.TaskFiles(place.OwnerFolder(x.Owner), x.ID))))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		accesstest.ByHandAt(t, cn.Access, filepath.Join(dir, "note.txt"), "a note of "+x.Title)
	}
	return cn, ids
}

// partComplete: the task id closed (or reopened) by alice.
func partComplete(t *testing.T, cn *Tasks, id string, done bool) {
	t.Helper()
	data := jsonobj.Obj{}
	data.Set("completed", done)
	if _, err := cn.UpdateTask(access.AsUser("alice"), id, data, ""); err != nil {
		t.Fatal(err)
	}
}

// partMoveAsked: the task id moved to the list to by alice, asked and said yes
// to; the error the write answers.
func partMoveAsked(t *testing.T, cn *Tasks, id, to string) error {
	return moveTask(cn, "alice", id, to, sharedtest.ConfirmOf(t, moveTask(cn, "alice", id, to, ""), to))
}

// heldBy: a copy of a task in a space's task file, and whose file it is.
type heldBy struct {
	owner access.Owner
	task  *access.Task
}

// taskDisk: what the wiki's folder holds of tasks: the copies of each
// task in the task files, by id (each run's wiki has its own ids:
// partWikiRun's ids say which is which); whose _tasks/files/<id>/ is there, by
// id.
type taskDisk struct {
	tasks map[string][]heldBy
	files map[string][]access.Owner
}

func (d taskDisk) in(id string, owner access.Owner) bool {
	return slices.ContainsFunc(d.tasks[id], func(h heldBy) bool { return h.owner == owner })
}

func lookAtTasks(t *testing.T, cn *Tasks) taskDisk {
	t.Helper()
	d := taskDisk{tasks: map[string][]heldBy{}, files: map[string][]access.Owner{}}
	if storetest.KeptWhole() {
		x1LookAtTasks(t, cn, d)
		return d
	}
	_ = filepath.WalkDir(cn.Cfg.Data, func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(cn.Cfg.Data, p)
		rel = filepath.ToSlash(rel)
		owner, ok := cn.TaskFiles.FileOwner(rel)
		if !ok {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		tasks, ok := taskmodel.Parse(raw)
		if !ok {
			t.Fatalf("%s: unreadable", rel)
		}
		for _, x := range tasks {
			d.tasks[x.ID] = append(d.tasks[x.ID], heldBy{owner, x})
		}
		return nil
	})
	for _, o := range cn.TaskFiles.EveryOwner() {
		entries, _ := os.ReadDir(filepath.Join(cn.Cfg.Data, filepath.FromSlash(place.OwnerFolder(o)), place.TaskFilesDir))
		for _, e := range entries {
			d.files[e.Name()] = append(d.files[e.Name()], o)
		}
	}
	return d
}

// partDoor: a write through one of the wiki's doors, on partContent's tasks
// (ids), as alice makes it.
type partDoor struct {
	name  string
	write func(t *testing.T, ph shared.PagesHeld, cn *Tasks, ids map[string]string) error
}

var partDoors = []partDoor{
	{"main to a made space", func(t *testing.T, ph shared.PagesHeld, cn *Tasks, ids map[string]string) error {
		return partMoveAsked(t, cn, ids["Sow"], "garden/beds")
	}},
	{"a made space to main", func(t *testing.T, ph shared.PagesHeld, cn *Tasks, ids map[string]string) error {
		return partMoveAsked(t, cn, ids["Dig"], "board")
	}},
	{"space to space", func(t *testing.T, ph shared.PagesHeld, cn *Tasks, ids map[string]string) error {
		return partMoveAsked(t, cn, ids["Dig"], "yard/plots")
	}},
	{"personal to a made space", func(t *testing.T, ph shared.PagesHeld, cn *Tasks, ids map[string]string) error {
		return partMoveAsked(t, cn, ids["Mend"], "garden/beds")
	}},
	{"closed this month, moved to a space", func(t *testing.T, ph shared.PagesHeld, cn *Tasks, ids map[string]string) error {
		return partMoveAsked(t, cn, ids["Weed"], "garden/beds")
	}},
	{"closed in an earlier month, moved to a space", func(t *testing.T, ph shared.PagesHeld, cn *Tasks, ids map[string]string) error {
		return partMoveAsked(t, cn, ids["Rake"], "garden/beds")
	}},
	{"closed", func(t *testing.T, ph shared.PagesHeld, cn *Tasks, ids map[string]string) error {
		data := jsonobj.Obj{}
		data.Set("completed", true)
		_, err := cn.UpdateTask(access.AsUser("alice"), ids["Sow"], data, "")
		return err
	}},
	{"reopened", func(t *testing.T, ph shared.PagesHeld, cn *Tasks, ids map[string]string) error {
		data := jsonobj.Obj{}
		data.Set("completed", false)
		_, err := cn.UpdateTask(access.AsUser("alice"), ids["Rake"], data, "")
		return err
	}},
	{"a list moved whole", func(t *testing.T, ph shared.PagesHeld, cn *Tasks, ids map[string]string) error {
		_, err := cn.SetListPlaceOp(ph, access.AsUser("alice"), "board", "garden", "", "")
		_, err = cn.SetListPlaceOp(ph, access.AsUser("alice"), "board", "garden", sharedtest.AskDigest(t, err), "")
		return err
	}},
	{"a list deleted into another space", func(t *testing.T, ph shared.PagesHeld, cn *Tasks, ids map[string]string) error {
		_, err := cn.DeleteListOp(ph, access.AsUser("alice"), "board", "garden/beds", false, "", "")
		_, err = cn.DeleteListOp(ph, access.AsUser("alice"), "board", "garden/beds", false, sharedtest.AskDigest(t, err), "")
		return err
	}},
	{"an ordinary edit", func(t *testing.T, ph shared.PagesHeld, cn *Tasks, ids map[string]string) error {
		data := jsonobj.Obj{}
		data.Set("title", "Sow again")
		_, err := cn.UpdateTask(access.AsUser("alice"), ids["Sow"], data, "")
		return err
	}},
}

// partWikiRun: what a door did, its k-th task file stopped (0: none): its
// wiki's ids of partTitles' tasks, the task files before and after, how
// many it came to, its error.
type partWikiRun struct {
	ids           map[string]string
	before, after taskDisk
	writes        int
	err           error
}

var errPartStopped = errors.New("stopped")

func (door partDoor) run(t *testing.T, k int) partWikiRun {
	t.Helper()
	cn, ids := partContent(t)
	r := partWikiRun{ids: ids}
	stop := func(string) error {
		r.writes++
		if r.writes == k {
			return errPartStopped
		}
		return nil
	}
	cn.TaskFiles.StopEach(stop)
	r.before = lookAtTasks(t, cn)
	cn.WithPagesLocked(func(ph shared.PagesHeld) { r.err = door.write(t, ph, cn, ids) })
	cn.TaskFiles.StopEach(nil)
	r.after = lookAtTasks(t, cn)
	return r
}

// A write through the wiki's doors that stops at any of its task files
// (the k-th, for every k) loses no task, as the store's own table asks
// (TestAWriteStoppedAtAnyFileLosesNoTask), here with the wiki's carry of
// a task's files and its doors: every task stays in a file, with its
// comment, in a space it was in or went to; and its files only in a space
// whose files hold it. Moves between spaces of
// every kind, open and closed (this month's, an earlier month's), a close,
// a reopen, a list moved whole or deleted into another space, an ordinary
// edit.
func TestAWriteThroughADoorStoppedAtAnyFileLosesNoTask(t *testing.T) {
	t.Parallel()
	for _, door := range partDoors {
		t.Run(door.name, func(t *testing.T) {
			t.Parallel()
			done := door.run(t, 0)
			if done.err != nil {
				t.Fatalf("the write: %v", done.err)
			}
			if done.writes == 0 {
				t.Fatal("the write wrote no task file")
			}
			checkDoorStopped(t, "written whole", done, done)
			t.Logf("%d task files", done.writes)
			for k := 1; k <= done.writes; k++ {
				r := door.run(t, k)
				if !errors.Is(r.err, errPartStopped) {
					t.Errorf("stopped at %d: the write answers %v", k, r.err)
				}
				checkDoorStopped(t, "stopped at "+strconv.Itoa(k), r, done)
			}
		})
	}
}

// checkDoorStopped: what TestAWriteThroughADoorStoppedAtAnyFileLosesNoTask
// asks of the run r (at says where it stopped), against done, the same
// write gone through.
func checkDoorStopped(t *testing.T, at string, r, done partWikiRun) {
	t.Helper()
	for _, title := range partTitles {
		id := r.ids[title]
		before := r.before.tasks[id][0]
		afterOwners := []access.Owner{}
		for _, h := range done.after.tasks[done.ids[title]] {
			afterOwners = append(afterOwners, h.owner)
		}
		copies := r.after.tasks[id]
		if len(copies) == 0 {
			t.Errorf("%s: %q is in no file", at, before.task.Title)
		}
		for _, h := range copies {
			if h.owner != before.owner && !slices.Contains(afterOwners, h.owner) {
				t.Errorf("%s: %q is in %q's files, neither where it was nor where it went", at, before.task.Title, h.owner)
			}
			if len(h.task.Comments) != len(before.task.Comments) {
				t.Errorf("%s: %q has the comments %v", at, before.task.Title, h.task.Comments)
			}
		}
		for _, o := range r.after.files[id] {
			if !r.after.in(id, o) {
				t.Errorf("%s: the files of %q are in %q's folder, which doesn't hold it", at, before.task.Title, o)
			}
		}
		if len(r.after.files[id]) == 0 {
			t.Errorf("%s: the files of %q are gone", at, before.task.Title)
		}
	}
}
