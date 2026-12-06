package wiki

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// moveWithYes: the task id moved to the list to by user, asked and said
// yes to; fails where it isn't moved.
func moveWithYes(t *testing.T, wk *Wiki, user, id, to string) {
	t.Helper()
	if err := moveTask(wk, user, id, to, confirmOf(t, moveTask(wk, user, id, to, ""), to)); err != nil {
		t.Fatal(err)
	}
}

// keptOf: what the Moved out of owner's space keeps under list, as its
// file has it, the latest first; fails where it can't be read.
func keptOf(t *testing.T, wk *Wiki, owner Owner, list string) []*movedEntry {
	t.Helper()
	m, err := wk.readMovedOut(wk.movedOutPath(owner), owner)
	if err != nil {
		t.Fatalf("the Moved out of %q: %v", owner, err)
	}
	var out []*movedEntry
	for _, e := range slices.Backward(m.Entries) {
		if e.List == list {
			out = append(out, e)
		}
	}
	return out
}

// onlyKept: the one entry the Moved out of owner's space keeps under list.
func onlyKept(t *testing.T, wk *Wiki, owner Owner, list string) *movedEntry {
	t.Helper()
	got := keptOf(t, wk, owner, list)
	if len(got) != 1 {
		t.Fatalf("the Moved out of %q keeps %d entries under %q, want 1: %+v", owner, len(got), list, got)
	}
	return got[0]
}

// A task moved to a list of another space stays with the list it left,
// as it was at the move, its comment too, with who moved it and where to;
// the list it went to keeps nothing.
func TestATaskMovedOutStaysWithTheListItLeft(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	task := newTestTask(t, wk, "carol", "Sow", false, "list", "board")
	if _, err := wk.AddComment(AsUser("carol"), task.ID, "Soak them first", "Comment"); err != nil {
		t.Fatal(err)
	}
	if got := keptOf(t, wk, taskmodel.SharedOwner, "board"); len(got) != 0 {
		t.Fatalf("Moved out before any move: %+v", got)
	}
	moveWithYes(t, wk, "alice", task.ID, "garden/beds")
	e := onlyKept(t, wk, taskmodel.SharedOwner, "board")
	if e.Kind != movedTask || e.By != "alice" || e.Left != "board" || e.To != taskmodel.SpaceOwner("garden").String() || e.ToList != "beds" {
		t.Errorf("the entry: %+v", e)
	}
	if len(e.tasks) != 1 || e.tasks[0].Title != "Sow" || len(e.tasks[0].Comments) != 1 || e.tasks[0].Comments[0].Text != "Soak them first" {
		t.Errorf("what is kept: %+v", e.tasks)
	}
	if got := keptOf(t, wk, taskmodel.SpaceOwner("garden"), "beds"); len(got) != 0 {
		t.Errorf("the list it went to keeps it as moved out: %+v", got)
	}
}

// Whatever the task becomes where it went (changed, commented, deleted for
// good there by an owner of that space), the space it left keeps it as it
// was there, comments included.
func TestMovedOutKeepsTheTaskAsItWasThere(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	task := newTestTask(t, wk, "carol", "Sow", false, "list", "board")
	if _, err := wk.AddComment(AsUser("carol"), task.ID, "Soak them first", "Comment"); err != nil {
		t.Fatal(err)
	}
	moveWithYes(t, wk, "bob", task.ID, "garden/beds")
	data := JSONObj{}
	data.Set("title", "Sow nothing")
	if _, err := wk.UpdateTask(AsUser("bob"), task.ID, data, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.AddComment(AsUser("bob"), task.ID, "Written in garden", "Comment"); err != nil {
		t.Fatal(err)
	}
	if err := wk.DeleteTask(AsUser("alice"), task.ID, "Delete task"); err != nil { // alice owns garden
		t.Fatal(err)
	}
	if got := onlyKept(t, wk, taskmodel.SharedOwner, "board"); got.tasks[0].Title != "Sow" || len(got.tasks[0].Comments) != 1 || got.tasks[0].CreatedBy != "carol" {
		t.Errorf("Moved out keeps what was written after the move: %+v", got.tasks[0])
	}
}

// A task moved back to the space it left keeps its entry there, beside
// it: nothing that comes into a space takes an entry away. So a writer who moves another's task out, takes her
// comment off it where it went and moves it back leaves the comment kept.
// A rename of the list takes its Moved out along.
func TestATaskMovedBackKeepsItsEntry(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	task := newTestTask(t, wk, "carol", "Sow", false, "list", "board")
	if _, err := wk.AddComment(AsUser("carol"), task.ID, "Soak them first", "Comment"); err != nil {
		t.Fatal(err)
	}
	moveWithYes(t, wk, "alice", task.ID, "garden/beds")
	data := JSONObj{}
	data.Set("comments", []any{})
	if _, err := wk.UpdateTask(AsUser("alice"), task.ID, data, ""); err != nil { // alice owns garden
		t.Fatal(err)
	}
	moveWithYes(t, wk, "alice", task.ID, "later")
	if got := onlyKept(t, wk, taskmodel.SharedOwner, "board"); len(got.tasks) != 1 || len(got.tasks[0].Comments) != 1 {
		t.Errorf("board keeps %+v", got)
	}
	if got := onlyKept(t, wk, taskmodel.SpaceOwner("garden"), "beds"); got.tasks[0].Title != "Sow" {
		t.Errorf("garden keeps %+v", got)
	}
	if _, err := wk.RenameListOp(AsUser("alice"), "garden/beds", "rows", ""); err != nil {
		t.Fatal(err)
	}
	if got := onlyKept(t, wk, taskmodel.SpaceOwner("garden"), "rows"); got.Left != "beds" {
		t.Errorf("after the rename: %+v", got)
	}
	if got := keptOf(t, wk, taskmodel.SpaceOwner("garden"), "beds"); len(got) != 0 {
		t.Errorf("the old name keeps it: %+v", got)
	}
}

// A list moved to another space whole is one entry of the list, with
// its settings, the owners it had and its tasks.
func TestAListMovedWholeIsOneEntry(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	if err := wk.SetListSettingsOp(AsUser("alice"), "garden/beds", map[string]string{"limit": "3"}); err != nil {
		t.Fatal(err)
	}
	newTestTask(t, wk, "bob", "Sow", false, "list", "garden/beds")
	newTestTask(t, wk, "bob", "Reap", false, "list", "garden/beds")
	_, err := wk.SetListPlaceOp(AsUser("alice"), "garden/beds", "yard", "", "")
	if _, err = wk.SetListPlaceOp(AsUser("alice"), "garden/beds", "yard", askDigest(t, err), ""); err != nil {
		t.Fatal(err)
	}
	e := onlyKept(t, wk, taskmodel.SpaceOwner("garden"), "beds")
	if e.Kind != movedList || len(e.tasks) != 2 || e.Settings["limit"] != "3" || !slices.Equal(e.Owners, []string{"alice"}) {
		t.Errorf("the entry: %+v", e)
	}
}

// A move keeps the names of the task's files, and the commit at which
// the space's history holds them as they were then.
func TestAMoveKeepsTheNamesOfTheTasksFiles(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	task := newTestTask(t, wk, "bob", "Sow", false, "list", "garden/beds")
	rel := TaskFilesFolder(taskmodel.SpaceOwner("garden"), task.ID) + "/_assets/plan.txt"
	commitFiles(t, wk, "Upload", map[string]string{rel: "rows of three"})
	moveWithYes(t, wk, "alice", task.ID, "yard/plots")
	e := onlyKept(t, wk, taskmodel.SpaceOwner("garden"), "beds")
	if !slices.Equal(e.Files[task.ID], []string{"_assets/plan.txt"}) {
		t.Fatalf("the files kept: %v", e.Files)
	}
	if b, ok := wk.gitBlob(e.Commit, rel); !ok || string(b) != "rows of three" {
		t.Errorf("the history at %q holds %q (%v)", e.Commit, b, ok)
	}
}

// Killed mid-move, after Moved out was written and before the task left,
// the entry stays beside the task that is still there, as beside a task
// moved back: no task is ever gone with nothing kept.
func TestAKillMidMoveLosesNoTask(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	task := newTestTask(t, wk, "alice", "Sow", false, "list", "board")
	board := wk.TaskFiles.PathIn(taskmodel.SharedOwner, "board", "tasks.json")
	before, err := os.ReadFile(board)
	if err != nil {
		t.Fatal(err)
	}
	moveWithYes(t, wk, "alice", task.ID, "garden/beds")
	// The kill: what the move kept is written, the task files as before.
	if err := os.MkdirAll(filepath.Dir(board), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(board, before, 0o644); err != nil {
		t.Fatal(err)
	}
	if e := onlyKept(t, wk, taskmodel.SharedOwner, "board"); e.tasks[0].Title != "Sow" {
		t.Errorf("after a move cut off, Moved out: %+v", e)
	}
}

// A move whose task files can't be written, failing before any is (here
// the main space's, written first, where something is in the way), keeps
// nothing: Moved out is as it was, the task where it was.
func TestAMoveThatFailsKeepsNothing(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	task := newTestTask(t, wk, "alice", "Sow", false, "list", "garden/beds")
	later := filepath.Dir(wk.TaskFiles.PathIn(taskmodel.SharedOwner, "later", "tasks.json"))
	if err := os.MkdirAll(filepath.Dir(later), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(later, []byte("in the way"), 0o644); err != nil {
		t.Fatal(err)
	}
	asked := moveTask(wk, "alice", task.ID, "later", "")
	if err := moveTask(wk, "alice", task.ID, "later", confirmOf(t, asked, "later")); err == nil {
		t.Fatal("the move went through")
	}
	if got := openByID(wk, "alice")[task.ID]; got == nil || got.List != "beds" {
		t.Fatalf("the task left garden/beds: %+v", got)
	}
	if got := keptOf(t, wk, taskmodel.SpaceOwner("garden"), "beds"); len(got) != 0 {
		t.Errorf("a move that failed is kept: %+v", got)
	}
}

// blockList: something in the way of the list's folder of owner, so the
// write of its file fails.
func blockList(t *testing.T, wk *Wiki, owner Owner, list string) {
	t.Helper()
	dir := filepath.Dir(wk.TaskFiles.PathIn(owner, list, "tasks.json"))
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
// is still in the space it left, and nothing is kept of a move that took
// nothing out. An open task, a closed one, a list moved whole.
func TestAMoveWhoseTargetFailsLosesNoTask(t *testing.T) {
	t.Parallel()
	garden := taskmodel.SpaceOwner("garden")
	for _, c := range []struct {
		name   string
		closed bool
		move   func(t *testing.T, wk *Wiki, id string) error
	}{
		{"an open task", false, func(t *testing.T, wk *Wiki, id string) error {
			return moveTask(wk, "alice", id, "garden/beds", confirmOf(t, moveTask(wk, "alice", id, "garden/beds", ""), "garden/beds"))
		}},
		{"a closed task", true, func(t *testing.T, wk *Wiki, id string) error {
			return moveTask(wk, "alice", id, "garden/beds", confirmOf(t, moveTask(wk, "alice", id, "garden/beds", ""), "garden/beds"))
		}},
		{"a list moved whole", false, func(t *testing.T, wk *Wiki, id string) error {
			_, err := wk.SetListPlaceOp(AsUser("alice"), "board", "garden", "", "")
			_, err = wk.SetListPlaceOp(AsUser("alice"), "board", "garden", askDigest(t, err), "")
			return err
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			wk := taskMoveWiki(t)
			wk.Cfg.GitEnabled = true
			wk.GitSetup()
			task := newTestTask(t, wk, "alice", "Sow", false, "list", "board")
			if c.closed {
				data := JSONObj{}
				data.Set("completed", true)
				if _, err := wk.UpdateTask(AsUser("alice"), task.ID, data, ""); err != nil {
					t.Fatal(err)
				}
			}
			to := "beds"
			if c.name == "a list moved whole" {
				to = "board"
			}
			blockList(t, wk, garden, to)
			if err := c.move(t, wk, task.ID); err == nil {
				t.Fatal("the move went through")
			}
			wk.TaskFiles.Lock()
			ids := wk.TaskFiles.IDsLocked()
			wk.TaskFiles.Unlock()
			if !ids[strings.ToLower(task.ID)] {
				t.Fatal("the task is in no space's files")
			}
			if got := keptOf(t, wk, taskmodel.SharedOwner, "board"); len(got) != 0 {
				t.Errorf("Moved out keeps a move that took nothing out: %+v", got)
			}
		})
	}
}

// A space's Moved out that can't be read refuses whole, before anything
// is written and before its question, every write that would write it: a
// rename of a list, a task's move out, a list's move out, a list deleted
// into another space. The task files, the registry and the unreadable
// file stay as they were.
func TestAnUnreadableMovedOutRefusesWhatWouldWriteIt(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	task := newTestTask(t, wk, "alice", "Sow", false, "list", "board")
	path := wk.movedOutPath(taskmodel.SharedOwner)
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	files := func() string {
		var all []string
		for _, rel := range []string{"_tasks/lists.json", "_tasks/lists/board/tasks.json", "spaces/garden/_tasks/lists.json", "spaces/garden/_tasks/lists/beds/tasks.json"} {
			raw, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)))
			all = append(all, string(raw))
		}
		raw, _ := os.ReadFile(path)
		return strings.Join(append(all, string(raw)), "\x00")
	}
	before := files()
	for name, write := range map[string]func() error{
		"rename": func() error { _, err := wk.RenameListOp(AsUser("alice"), "board", "rows", ""); return err },
		"task's move": func() error {
			return moveTask(wk, "alice", task.ID, "garden/beds", "")
		},
		"list's move": func() error { _, err := wk.SetListPlaceOp(AsUser("alice"), "board", "garden", "", ""); return err },
		"delete into another space": func() error {
			_, err := wk.DeleteListOp(AsUser("alice"), "board", "garden/beds", false, "", "")
			return err
		},
	} {
		err := write()
		var ask *AskError
		if err == nil || errors.As(err, &ask) {
			t.Errorf("%s: not refused (%v)", name, err)
		}
		if files() != before {
			t.Errorf("%s: written", name)
		}
	}
	if got := openByID(wk, "alice")[task.ID]; got == nil || got.List != "board" {
		t.Errorf("the task: %+v", got)
	}
}

// A task moved out, back and out again, alike but for its moves, adds no
// second entry; changed meanwhile, it does.
func TestAMoveOutAndBackAddsNoSecondEntry(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	task := newTestTask(t, wk, "alice", "Sow", false, "list", "board")
	for range 3 {
		moveWithYes(t, wk, "alice", task.ID, "garden/beds")
		moveWithYes(t, wk, "alice", task.ID, "board")
	}
	if got := keptOf(t, wk, taskmodel.SharedOwner, "board"); len(got) != 1 {
		t.Errorf("after three moves out and back, board keeps %d entries", len(got))
	}
	data := JSONObj{}
	data.Set("title", "Sow early")
	if _, err := wk.UpdateTask(AsUser("alice"), task.ID, data, ""); err != nil {
		t.Fatal(err)
	}
	moveWithYes(t, wk, "alice", task.ID, "garden/beds")
	if got := keptOf(t, wk, taskmodel.SharedOwner, "board"); len(got) != 2 || got[0].tasks[0].Title != "Sow early" {
		t.Errorf("after a change and a move out, board keeps %+v", got)
	}
}

// A space's Moved out keeps at most movedOutMost entries: a move out of a
// space whose Moved out is full is refused before its question, a list's
// too, and nothing is written, no entry dropped; with room again (an
// entry taken out by hand), the move is asked again.
func TestAFullMovedOutRefusesAMoveOut(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	first := newTestTask(t, wk, "alice", "Sow", false, "list", "board")
	moveWithYes(t, wk, "alice", first.ID, "garden/beds")
	path := wk.movedOutPath(taskmodel.SharedOwner)
	m, err := wk.readMovedOut(path, taskmodel.SharedOwner)
	if err != nil {
		t.Fatal(err)
	}
	for len(m.Entries) < movedOutMost {
		e := *m.Entries[0]
		e.ID = UUID4()
		m.Entries = append(m.Entries, &e)
	}
	if err := m.write(wk, path); err != nil {
		t.Fatal(err)
	}
	full, _ := os.ReadFile(path)
	task := newTestTask(t, wk, "alice", "Reap", false, "list", "board")
	_, listErr := wk.SetListPlaceOp(AsUser("alice"), "board", "garden", "", "")
	for name, err := range map[string]error{"task": moveTask(wk, "alice", task.ID, "garden/beds", ""), "list": listErr} {
		var ask *AskError
		if err == nil || errors.As(err, &ask) || !strings.Contains(err.Error(), "its Moved out keeps 1000 entries, the most it keeps") {
			t.Errorf("%s: %v", name, err)
		}
		if strings.Contains(err.Error(), "garden") {
			t.Errorf("%s: the refusal names the space it would enter: %v", name, err)
		}
	}
	if raw, _ := os.ReadFile(path); string(raw) != string(full) {
		t.Errorf("a refused move changed Moved out")
	}
	m.Entries = m.Entries[1:]
	if err := m.write(wk, path); err != nil {
		t.Fatal(err)
	}
	var ask *AskError
	if err := moveTask(wk, "alice", task.ID, "garden/beds", ""); !errors.As(err, &ask) {
		t.Errorf("with room again, the move: %v", err)
	}
}

// An entry a hand-edit left without tasks, or with an item that is no
// task, makes the file unreadable: a move out of its space is refused, the
// file not written back with less.
func TestAHandEditedEntryWithoutTasksIsUnreadable(t *testing.T) {
	t.Parallel()
	for _, tasks := range []string{`["Sow, by hand"]`, `[]`} {
		wk := taskMoveWiki(t)
		path := wk.movedOutPath(taskmodel.SharedOwner)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		hand := `{"entries":[{"id":"e1","kind":"task","list":"board","left":"board","by":"bob","at":"2026-01-01T00:00:00","tasks":` + tasks + `}]}`
		if err := os.WriteFile(path, []byte(hand), 0o644); err != nil {
			t.Fatal(err)
		}
		task := newTestTask(t, wk, "alice", "Reap", false, "list", "board")
		if err := moveTask(wk, "alice", task.ID, "garden/beds", ""); err == nil || strings.Contains(err.Error(), "see") {
			t.Errorf("tasks %s: the move: %v", tasks, err)
		}
		if raw, _ := os.ReadFile(path); string(raw) != hand {
			t.Errorf("tasks %s: written back as %s", tasks, raw)
		}
	}
}

// Out of a personal space too: what moves out of a private list is kept
// in its user's own space.
func TestMovedOutOfAPersonalSpace(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	task := newTestTask(t, wk, "alice", "Sow", true)
	moveWithYes(t, wk, "alice", task.ID, "garden/beds")
	own := wk.InboxOwner(AsUser("alice"))
	m, err := wk.readMovedOut(wk.movedOutPath(own), own)
	if err != nil || len(m.Entries) != 1 || m.Entries[0].tasks[0].Title != "Sow" {
		t.Errorf("alice's own space keeps %+v (%v)", m, err)
	}
}

// inNoFile: the task id is in no space's task files.
func inNoFile(wk *Wiki, id string) bool {
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	return !wk.TaskFiles.IDsLocked()[strings.ToLower(id)]
}

// A write that fails part way loses no task, whatever file of whichever
// space fails: a task closed in an earlier month (kept in its month's
// file) whose move's target fails; two tasks that swap spaces in one
// write, where every space both gains and loses one.
func TestAWriteThatFailsPartWayLosesNoTask(t *testing.T) {
	t.Parallel()
	garden := taskmodel.SpaceOwner("garden")
	t.Run("an archived task", func(t *testing.T) {
		wk := taskMoveWiki(t)
		task := newTestTask(t, wk, "alice", "Sow", false, "list", "board")
		data := JSONObj{}
		data.Set("completed", true)
		if _, err := wk.UpdateTask(AsUser("alice"), task.ID, data, ""); err != nil {
			t.Fatal(err)
		}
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
		blockList(t, wk, garden, "beds")
		if err := moveTask(wk, "alice", task.ID, "garden/beds", confirmOf(t, moveTask(wk, "alice", task.ID, "garden/beds", ""), "garden/beds")); err == nil {
			t.Fatal("the move went through")
		}
		if inNoFile(wk, task.ID) {
			t.Error("the task is in no space's files")
		}
	})
	t.Run("two tasks swap spaces", func(t *testing.T) {
		wk := taskMoveWiki(t)
		if _, err := wk.CreateListOp(AsUser("alice"), "rows", false, false, "garden", ""); err != nil {
			t.Fatal(err)
		}
		a := newTestTask(t, wk, "alice", "Sow", false, "list", "board")
		b := newTestTask(t, wk, "alice", "Reap", false, "list", "garden/beds")
		blockList(t, wk, garden, "rows")
		wk.TaskFiles.Lock()
		active, closed, err := wk.TaskFiles.ReadForWriteLocked(AsUser("alice"))
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range active {
			switch x.ID {
			case a.ID:
				wk.TaskFiles.Leaves(x.ID, x.Owner, x.List, nil)
				x.Owner, x.List = garden, "rows"
			case b.ID:
				wk.TaskFiles.Leaves(x.ID, x.Owner, x.List, nil)
				x.Owner, x.List = taskmodel.SharedOwner, "board"
			}
		}
		err = wk.TaskFiles.WriteBothLocked(AsUser("alice"), active, closed, "Swap")
		wk.TaskFiles.Unlock()
		if err == nil {
			t.Fatal("the write went through")
		}
		for _, x := range []*Task{a, b} {
			if inNoFile(wk, x.ID) {
				t.Errorf("%s is in no space's files", x.Title)
			}
		}
	})
}
