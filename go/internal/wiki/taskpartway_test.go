package wiki

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// The tasks every case below starts from, by title: in the main space's
// board two open ones, one closed this month and one closed in January
// 2020 (in its archive); in garden's beds one; in alice's own list one.
// Each has a comment and a file of its own (in its space's
// _tasks/files/<id>/).
var partTitles = []string{"Sow", "Reap", "Weed", "Rake", "Dig", "Mend"}

// partWiki: taskMoveWiki with partTitles' tasks; their ids by title.
func partWiki(t *testing.T) (*Wiki, map[string]string) {
	t.Helper()
	wk := taskMoveWiki(t)
	ids := map[string]string{}
	for _, c := range []struct{ title, list string }{
		{"Sow", "board"}, {"Reap", "board"}, {"Weed", "board"}, {"Rake", "board"}, {"Dig", "garden/beds"}, {"Mend", ownList(t, wk, "alice")},
	} {
		ids[c.title] = newTestTask(t, wk, "alice", c.title, false, "list", c.list).ID
		if _, err := wk.AddComment(AsUser("alice"), ids[c.title], "About "+c.title, "Comment"); err != nil {
			t.Fatal(err)
		}
	}
	complete(t, wk, ids["Rake"], true)
	// Rake into its month's archive, as a write files a task closed then.
	closed := wk.TaskFiles.PathIn(taskmodel.SharedOwner, "board", "closed.json")
	tasks, err := taskfiles.ReadStrict(closed)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("closed: %v %v", tasks, err)
	}
	tasks[0].ClosedAt = "2020-01-05T10:00:00"
	if err := taskfiles.Write(wk.TaskFiles.PathIn(taskmodel.SharedOwner, "board", "closed-2020-01.json"), tasks); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(closed); err != nil {
		t.Fatal(err)
	}
	complete(t, wk, ids["Weed"], true)
	wk.TaskFiles.Lock()
	all := wk.TaskFiles.EveryLocked()
	wk.TaskFiles.Unlock()
	for _, x := range all {
		dir := filepath.Join(wk.Cfg.Data, filepath.FromSlash(TaskFilesFolder(x.Owner, x.ID)))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("a note of "+x.Title), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return wk, ids
}

// complete: the task id closed (or reopened) by alice.
func complete(t *testing.T, wk *Wiki, id string, done bool) {
	t.Helper()
	data := JSONObj{}
	data.Set("completed", done)
	if _, err := wk.UpdateTask(AsUser("alice"), id, data, ""); err != nil {
		t.Fatal(err)
	}
}

// moveAsked: the task id moved to the list to by alice, asked and said yes
// to; the error the write answers.
func moveAsked(t *testing.T, wk *Wiki, id, to string) error {
	return moveTask(wk, "alice", id, to, confirmOf(t, moveTask(wk, "alice", id, to, ""), to))
}

// heldBy: a copy of a task in a space's task file, and whose file it is.
type heldBy struct {
	owner Owner
	task  *Task
}

// taskDisk: what the wiki's folder holds of tasks: the copies of each
// task in the task files, by id (each run's wiki has its own ids:
// partWikiRun's ids say which is which); whose _tasks/files/<id>/ is there, by
// id; the ids each space's Moved out keeps, and its entries' ids; every
// task file's and Moved out's bytes.
type taskDisk struct {
	tasks   map[string][]heldBy
	files   map[string][]Owner
	kept    map[Owner][]string
	entries map[Owner][]string
	bytes   map[string]string
}

func (d taskDisk) in(id string, owner Owner) bool {
	return slices.ContainsFunc(d.tasks[id], func(h heldBy) bool { return h.owner == owner })
}

func lookAtTasks(t *testing.T, wk *Wiki) taskDisk {
	t.Helper()
	d := taskDisk{tasks: map[string][]heldBy{}, files: map[string][]Owner{}, kept: map[Owner][]string{}, entries: map[Owner][]string{}, bytes: map[string]string{}}
	_ = filepath.WalkDir(wk.Cfg.Data, func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(wk.Cfg.Data, p)
		rel = filepath.ToSlash(rel)
		owner, ok := wk.TaskFiles.FileOwner(rel)
		if !ok && !isMovedOutFile(rel) {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		d.bytes[rel] = string(raw)
		if ok {
			tasks, ok := taskmodel.Parse(raw)
			if !ok {
				t.Fatalf("%s: unreadable", rel)
			}
			for _, x := range tasks {
				d.tasks[x.ID] = append(d.tasks[x.ID], heldBy{owner, x})
			}
		}
		return nil
	})
	for _, o := range wk.TaskFiles.EveryOwner() {
		entries, _ := os.ReadDir(filepath.Join(wk.Cfg.Data, filepath.FromSlash(OwnerFolder(o)), TaskFilesDir))
		for _, e := range entries {
			d.files[e.Name()] = append(d.files[e.Name()], o)
		}
		m, err := wk.readMovedOut(wk.movedOutPath(o), o)
		if err != nil {
			t.Fatalf("the Moved out of %q: %v", o, err)
		}
		for _, e := range m.Entries {
			d.entries[o] = append(d.entries[o], e.ID)
			for _, x := range e.tasks {
				d.kept[o] = append(d.kept[o], x.ID)
			}
		}
	}
	return d
}

// partDoor: a write through one of the wiki's doors, on partWiki's tasks
// (ids), as alice makes it.
type partDoor struct {
	name  string
	write func(t *testing.T, wk *Wiki, ids map[string]string) error
}

var partDoors = []partDoor{
	{"main to a made space", func(t *testing.T, wk *Wiki, ids map[string]string) error {
		return moveAsked(t, wk, ids["Sow"], "garden/beds")
	}},
	{"a made space to main", func(t *testing.T, wk *Wiki, ids map[string]string) error {
		return moveAsked(t, wk, ids["Dig"], "board")
	}},
	{"space to space", func(t *testing.T, wk *Wiki, ids map[string]string) error {
		return moveAsked(t, wk, ids["Dig"], "yard/plots")
	}},
	{"personal to a made space", func(t *testing.T, wk *Wiki, ids map[string]string) error {
		return moveAsked(t, wk, ids["Mend"], "garden/beds")
	}},
	{"closed this month, moved to a space", func(t *testing.T, wk *Wiki, ids map[string]string) error {
		return moveAsked(t, wk, ids["Weed"], "garden/beds")
	}},
	{"closed in an earlier month, moved to a space", func(t *testing.T, wk *Wiki, ids map[string]string) error {
		return moveAsked(t, wk, ids["Rake"], "garden/beds")
	}},
	{"closed", func(t *testing.T, wk *Wiki, ids map[string]string) error {
		data := JSONObj{}
		data.Set("completed", true)
		_, err := wk.UpdateTask(AsUser("alice"), ids["Sow"], data, "")
		return err
	}},
	{"reopened", func(t *testing.T, wk *Wiki, ids map[string]string) error {
		data := JSONObj{}
		data.Set("completed", false)
		_, err := wk.UpdateTask(AsUser("alice"), ids["Rake"], data, "")
		return err
	}},
	{"a list moved whole", func(t *testing.T, wk *Wiki, ids map[string]string) error {
		_, err := wk.SetListPlaceOp(AsUser("alice"), "board", "garden", "", "")
		_, err = wk.SetListPlaceOp(AsUser("alice"), "board", "garden", askDigest(t, err), "")
		return err
	}},
	{"a list deleted into another space", func(t *testing.T, wk *Wiki, ids map[string]string) error {
		_, err := wk.DeleteListOp(AsUser("alice"), "board", "garden/beds", false, "", "")
		_, err = wk.DeleteListOp(AsUser("alice"), "board", "garden/beds", false, askDigest(t, err), "")
		return err
	}},
	{"a restore from Moved out", func(t *testing.T, wk *Wiki, ids map[string]string) error {
		e := onlyEntry(t, wk, "alice", "garden/beds")
		_, _, err := wk.RestoreMovedOut(AsUser("alice"), "garden/beds", e.ID, "")
		return err
	}},
	{"an ordinary edit", func(t *testing.T, wk *Wiki, ids map[string]string) error {
		data := JSONObj{}
		data.Set("title", "Sow again")
		_, err := wk.UpdateTask(AsUser("alice"), ids["Sow"], data, "")
		return err
	}},
}

// partWikiRun: what a door did, its k-th task file (or Moved out) stopped
// (0: none): its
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
	wk, ids := partWiki(t)
	if door.name == "a restore from Moved out" {
		if err := moveAsked(t, wk, ids["Dig"], "board"); err != nil {
			t.Fatal(err)
		}
	}
	r := partWikiRun{ids: ids}
	stop := func(string) error {
		r.writes++
		if r.writes == k {
			return errPartStopped
		}
		return nil
	}
	// Moved out stops too, before it is written: as a kill there, after
	// the task files if it came after them.
	keep := wk.TaskFiles.Leave
	wk.TaskFiles.Leave = func(user Asker, left []taskfiles.Left) ([]string, func(), error) {
		if err := stop(""); err != nil {
			return nil, nil, err
		}
		return keep(user, left)
	}
	wk.TaskFiles.StopEach(stop)
	r.before = lookAtTasks(t, wk)
	r.err = door.write(t, wk, ids)
	wk.TaskFiles.StopEach(nil)
	wk.TaskFiles.Leave = keep
	r.after = lookAtTasks(t, wk)
	return r
}

// A write through the wiki's doors that stops at any of its task files or
// before its Moved out (the k-th, for every k) loses no task, as the store's own table asks
// (TestAWriteStoppedAtAnyFileLosesNoTask), here with the wiki's own Moved
// out, its carry of a task's files and its doors: every task stays in a
// file, with its comment, in a space it was in or went to; its files only
// in a space whose files hold it; the space it left (or is on its way out
// of) keeps it under Moved out; a write that changed no task file changed
// no Moved out; and no entry leaves Moved out (a restore's goes once its
// tasks are written). Moves between spaces of every kind, open and closed
// (this month's, an earlier month's), a close, a reopen, a list moved
// whole or deleted into another space, a restore, an ordinary edit.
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
			t.Logf("%d task files and Moved out", done.writes)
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
		afterOwners := []Owner{}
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
		left := len(afterOwners) > 0 && !slices.Contains(afterOwners, before.owner)
		if left && (!r.after.in(id, before.owner) || slices.ContainsFunc(afterOwners, func(o Owner) bool { return r.after.in(id, o) })) &&
			!slices.Contains(r.after.kept[before.owner], id) {
			t.Errorf("%s: %q left %q (or is on its way), whose Moved out doesn't keep it", at, before.task.Title, before.owner)
		}
	}
	taskFileChanged, movedOutChanged := false, false
	for p := range mergedKeys(r.before.bytes, r.after.bytes) {
		if r.before.bytes[p] == r.after.bytes[p] {
			continue
		}
		if isMovedOutFile(p) {
			movedOutChanged = true
		} else {
			taskFileChanged = true
		}
	}
	if movedOutChanged && !taskFileChanged {
		t.Errorf("%s: no task file changed, yet Moved out did", at)
	}
	if at != "written whole" {
		for o, entries := range r.before.entries {
			for _, e := range entries {
				if !slices.Contains(r.after.entries[o], e) {
					t.Errorf("%s: the entry %s left the Moved out of %q", at, e, o)
				}
			}
		}
	}
}

// mergedKeys: the keys of a and b.
func mergedKeys(a, b map[string]string) map[string]bool {
	out := map[string]bool{}
	for k := range a {
		out[k] = true
	}
	for k := range b {
		out[k] = true
	}
	return out
}
