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

// movedOutOf: the Moved out of the list ref as user reads it; fails on a
// refusal.
func movedOutOf(t *testing.T, wk *Wiki, user, ref string) []MovedOutEntry {
	t.Helper()
	got, err := wk.MovedOut(AsUser(user), ref)
	if err != nil {
		t.Fatalf("%s reads the Moved out of %s: %v", user, ref, err)
	}
	return got
}

// onlyEntry: the one entry of the Moved out of ref, as user reads it.
func onlyEntry(t *testing.T, wk *Wiki, user, ref string) MovedOutEntry {
	t.Helper()
	got := movedOutOf(t, wk, user, ref)
	if len(got) != 1 {
		t.Fatalf("the Moved out of %s has %d entries for %s, want 1: %+v", ref, len(got), user, got)
	}
	return got[0]
}

// A task moved to a list of another space stays with the list it left,
// as it was at the move, its comment too: under Moved out, where the line
// says who moved it, and where to only to who sees that space. bob, who
// writes in garden and sees the main space, reads where it went; carol,
// in the main space only, reads that it moved out.
func TestATaskMovedOutStaysWithTheListItLeft(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	task := newTestTask(t, wk, "carol", "Sow", false, "list", "board")
	if _, err := wk.AddComment(AsUser("carol"), task.ID, "Soak them first", "Comment"); err != nil {
		t.Fatal(err)
	}
	if got := movedOutOf(t, wk, "carol", "board"); len(got) != 0 {
		t.Fatalf("Moved out before any move: %+v", got)
	}
	moveWithYes(t, wk, "alice", task.ID, "garden/beds")
	carol := onlyEntry(t, wk, "carol", "board")
	if carol.Line != "alice moved “Sow” out of this space" || carol.To != "" || strings.Contains(carol.Line, "garden") {
		t.Errorf("carol, outside garden, reads %q (to %q)", carol.Line, carol.To)
	}
	if bob := onlyEntry(t, wk, "bob", "board"); bob.Line != "alice moved “Sow” to #garden/beds" || bob.To != "garden/beds" {
		t.Errorf("bob, in garden, reads %q (to %q)", bob.Line, bob.To)
	}
	if len(carol.Tasks) != 1 || carol.Tasks[0].Title != "Sow" || len(carol.Tasks[0].Comments) != 1 || carol.Tasks[0].Comments[0].Text != "Soak them first" {
		t.Errorf("what is kept: %+v", carol.Tasks)
	}
	if !carol.CanRestore || carol.Kind != movedTask || carol.Title != "Sow" {
		t.Errorf("carol's entry: %+v", carol)
	}
	if got := movedOutOf(t, wk, "alice", "garden/beds"); len(got) != 0 {
		t.Errorf("the list it went to keeps it as moved out: %+v", got)
	}
}

// Whatever the task becomes where it went (changed, commented, deleted for
// good there by an owner of that space), a restore brings back what the
// space it left had, comments included, its maker too, as a task of its
// own under a new id, while the one that moved goes on apart; the entry
// then leaves Moved out.
func TestARestoreBringsBackTheTaskAsItWasThere(t *testing.T) {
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
	if got := onlyEntry(t, wk, "carol", "board"); got.Tasks[0].Title != "Sow" || len(got.Tasks[0].Comments) != 1 {
		t.Errorf("Moved out shows what was written after the move: %+v", got.Tasks[0])
	}
	if err := wk.DeleteTask(AsUser("alice"), task.ID, "Delete task"); err != nil { // alice owns garden
		t.Fatal(err)
	}
	e := onlyEntry(t, wk, "carol", "board")
	restored, _, err := wk.RestoreMovedOut(AsUser("carol"), "board", e.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(restored) != 1 {
		t.Fatalf("restored %d tasks", len(restored))
	}
	back := openByID(wk, "carol")[restored[0].ID]
	switch {
	case back == nil:
		t.Fatal("the restored task isn't in board")
	case back.ID == task.ID:
		t.Errorf("the restored task took the id of the one that moved")
	case back.Title != "Sow" || back.List != "board" || back.CreatedBy != "carol" ||
		len(back.Comments) != 1 || back.Comments[0].Text != "Soak them first":
		t.Errorf("restored: %+v", back)
	}
	if got := movedOutOf(t, wk, "carol", "board"); len(got) != 0 {
		t.Errorf("Moved out after the restore: %+v", got)
	}
	if _, _, err := wk.RestoreMovedOut(AsUser("carol"), "board", e.ID, ""); err == nil {
		t.Errorf("a second restore of the same entry went through")
	}
}

// A member who only reads (a viewer) sees Moved out and restores nothing,
// takes nothing out; who isn't in the space, and an address of a space
// there isn't, is answered alike, as a list there is none of.
func TestMovedOutAsAReaderAndAsSomeoneOutside(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	task := newTestTask(t, wk, "alice", "Sow", false, "list", "board")
	moveWithYes(t, wk, "alice", task.ID, "garden/beds")
	e := onlyEntry(t, wk, "vera", "board")
	if e.CanRestore || e.CanRemove {
		t.Errorf("vera, a viewer, may restore %v, remove %v", e.CanRestore, e.CanRemove)
	}
	if _, _, err := wk.RestoreMovedOut(AsUser("vera"), "board", e.ID, ""); err == nil {
		t.Errorf("vera restored it")
	}
	if err := wk.RemoveMovedOut(AsUser("vera"), "board", e.ID, ""); err == nil {
		t.Errorf("vera took it out")
	}
	back := newTestTask(t, wk, "alice", "Reap", false, "list", "garden/beds")
	moveWithYes(t, wk, "alice", back.ID, "board")
	g := onlyEntry(t, wk, "alice", "garden/beds")
	errText := func(err error) string {
		if err == nil {
			return "<nil>"
		}
		return err.Error()
	}
	_, inGarden := wk.MovedOut(AsUser("carol"), "garden/beds")
	_, nowhere := wk.MovedOut(AsUser("carol"), "nospace/beds")
	_, _, restoreGarden := wk.RestoreMovedOut(AsUser("carol"), "garden/beds", g.ID, "")
	_, _, restoreNowhere := wk.RestoreMovedOut(AsUser("carol"), "nospace/beds", g.ID, "")
	removeGarden := wk.RemoveMovedOut(AsUser("carol"), "garden/beds", g.ID, "")
	removeNowhere := wk.RemoveMovedOut(AsUser("carol"), "nospace/beds", g.ID, "")
	for _, c := range []struct{ door, inside, none string }{
		{"read", errText(inGarden), errText(nowhere)},
		{"restore", errText(restoreGarden), errText(restoreNowhere)},
		{"remove", errText(removeGarden), errText(removeNowhere)},
	} {
		if c.inside == "<nil>" || strings.ReplaceAll(c.inside, "garden", "nospace") != c.none {
			t.Errorf("%s: a space carol isn't in answers %q, one there isn't %q", c.door, c.inside, c.none)
		}
	}
	if len(movedOutOf(t, wk, "alice", "garden/beds")) != 1 {
		t.Errorf("carol's tries changed garden's Moved out")
	}
}

// A task moved back to the space it left keeps its entry there, beside
// it: nothing that comes into a space takes an entry away, only a restore
// and Remove do. So a writer who moves another's task out, takes her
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
	if got := onlyEntry(t, wk, "carol", "board"); len(got.Tasks) != 1 || len(got.Tasks[0].Comments) != 1 {
		t.Errorf("board keeps %+v", got)
	}
	if got := onlyEntry(t, wk, "alice", "garden/beds"); got.Title != "Sow" {
		t.Errorf("garden keeps %+v", got)
	}
	if _, err := wk.RenameListOp(AsUser("alice"), "garden/beds", "rows", ""); err != nil {
		t.Fatal(err)
	}
	if got := onlyEntry(t, wk, "alice", "garden/rows"); got.List != "garden/rows" {
		t.Errorf("after the rename: %+v", got)
	}
	if got := movedOutOf(t, wk, "alice", "garden/beds"); len(got) != 0 {
		t.Errorf("the old name keeps it: %+v", got)
	}
}

// A list moved to another space whole is one entry of the list, restored
// whole: the list made again with its settings and the owners it had
// (not who restores it), its tasks back as their own. Where the space it
// went to ended since, the line no longer names it.
func TestAListMovedWholeIsOneEntry(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	if err := wk.SetListSettingsOp(AsUser("alice"), "garden/beds", map[string]string{"limit": "3"}); err != nil {
		t.Fatal(err)
	}
	one := newTestTask(t, wk, "bob", "Sow", false, "list", "garden/beds")
	two := newTestTask(t, wk, "bob", "Reap", false, "list", "garden/beds")
	_, err := wk.SetListPlaceOp(AsUser("alice"), "garden/beds", "yard", "", "")
	if _, err = wk.SetListPlaceOp(AsUser("alice"), "garden/beds", "yard", askDigest(t, err), ""); err != nil {
		t.Fatal(err)
	}
	e := onlyEntry(t, wk, "bob", "garden/beds")
	if e.Kind != movedList || len(e.Tasks) != 2 || e.Line != "alice moved the list “beds” out of this space" {
		t.Errorf("bob, outside yard, reads %+v", e)
	}
	if a := onlyEntry(t, wk, "alice", "garden/beds"); a.Line != "alice moved the list “beds” to #yard/beds" {
		t.Errorf("alice reads %q", a.Line)
	}
	if err := os.Remove(wk.StatePath(spaceFilesDir, "yard")); err != nil {
		t.Fatal(err)
	}
	wk.takeSpacesNow()
	if a := onlyEntry(t, wk, "alice", "garden/beds"); a.To != "" || strings.Contains(a.Line, "yard") {
		t.Errorf("with yard ended alice reads %q", a.Line)
	}
	restored, _, err := wk.RestoreMovedOut(AsUser("bob"), "garden/beds", e.ID, "")
	if err != nil || len(restored) != 2 {
		t.Fatalf("restored %d: %v", len(restored), err)
	}
	l, ok := wk.TaskLists(AsUser("bob"))["garden/beds"]
	if !ok || l.Params.Get("limit") != "3" {
		t.Errorf("the list made again: %+v (there: %v)", l, ok)
	}
	reg, err := wk.TaskFiles.ReadListsStrict(taskmodel.SpaceOwner("garden"))
	if err != nil {
		t.Fatal(err)
	}
	if made := reg.Find("beds"); made == nil || !slices.Equal(made.Owners(), []string{"alice"}) {
		t.Errorf("the list made again is owned by %v, not by alice, who owned it", made.Owners())
	}
	for _, r := range restored {
		if r.ID == one.ID || r.ID == two.ID || r.List != "beds" {
			t.Errorf("restored %+v", r)
		}
	}
}

// A restore copies the task's files back from the space's history, by the
// id it is restored under, and its text links them by that id; the task
// that moved keeps its own.
func TestARestoreCopiesTheFilesBackFromTheHistory(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	task := newTestTask(t, wk, "bob", "Sow", false, "list", "garden/beds")
	rel := TaskFilesFolder(taskmodel.SpaceOwner("garden"), task.ID) + "/_assets/plan.txt"
	commitFiles(t, wk, "Upload", map[string]string{rel: "rows of three"})
	data := JSONObj{}
	data.Set("description", "See /_tasks/files/"+task.ID+"/_assets/plan.txt")
	if _, err := wk.UpdateTask(AsUser("bob"), task.ID, data, ""); err != nil {
		t.Fatal(err)
	}
	moveWithYes(t, wk, "alice", task.ID, "yard/plots")
	if _, err := os.Stat(filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))); err == nil {
		t.Fatal("the file stayed in garden's folder after the move")
	}
	e := onlyEntry(t, wk, "bob", "garden/beds")
	restored, _, err := wk.RestoreMovedOut(AsUser("bob"), "garden/beds", e.ID, "")
	if err != nil || len(restored) != 1 {
		t.Fatalf("restored %d: %v", len(restored), err)
	}
	r := restored[0]
	got, err := os.ReadFile(filepath.Join(wk.Cfg.Data, filepath.FromSlash(TaskFilesFolder(taskmodel.SpaceOwner("garden"), r.ID)), "_assets", "plan.txt"))
	if err != nil || string(got) != "rows of three" {
		t.Errorf("the restored task's file: %q %v", got, err)
	}
	if r.Description != "See /_tasks/files/"+r.ID+"/_assets/plan.txt" {
		t.Errorf("its description: %q", r.Description)
	}
	if moved := openByID(wk, "alice")[task.ID]; moved == nil || !strings.Contains(moved.Description, task.ID) {
		t.Errorf("the task that moved: %+v", moved)
	}
}

// A restore brings each file as it was at its move, read at the commit
// the move was written on: after the task moved back (its folder in the
// space again since), and after the mover changed the file where it went
// and moved it back and out again, the first move's entry restores
// garden's own. Where the history doesn't hold them (no git), the task
// comes back without its files, and the restorer is told which.
func TestARestoreBringsTheFilesAsTheyWereAtTheMove(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	garden, yard := taskmodel.SpaceOwner("garden"), taskmodel.SpaceOwner("yard")
	task := newTestTask(t, wk, "bob", "Sow", false, "list", "garden/beds")
	commitFiles(t, wk, "Upload", map[string]string{TaskFilesFolder(garden, task.ID) + "/_assets/plan.txt": "rows of three"})
	moveWithYes(t, wk, "alice", task.ID, "yard/plots")
	commitFiles(t, wk, "Change", map[string]string{TaskFilesFolder(yard, task.ID) + "/_assets/plan.txt": "nothing"})
	moveWithYes(t, wk, "alice", task.ID, "garden/beds")
	moveWithYes(t, wk, "alice", task.ID, "yard/plots")
	entries := movedOutOf(t, wk, "bob", "garden/beds")
	if len(entries) != 2 {
		t.Fatalf("garden keeps %d entries", len(entries))
	}
	for i, want := range []string{"nothing", "rows of three"} { // the latest first
		restored, missing, err := wk.RestoreMovedOut(AsUser("bob"), "garden/beds", entries[i].ID, "")
		if err != nil || len(restored) != 1 || len(missing) != 0 {
			t.Fatalf("restored %d, missing %v: %v", len(restored), missing, err)
		}
		got, err := os.ReadFile(filepath.Join(wk.Cfg.Data, filepath.FromSlash(TaskFilesFolder(garden, restored[0].ID)), "_assets", "plan.txt"))
		if err != nil || string(got) != want {
			t.Errorf("entry %d restored the file as %q (%v), want %q", i, got, err, want)
		}
	}

	wk.Cfg.GitEnabled = false
	other := newTestTask(t, wk, "bob", "Reap", false, "list", "garden/beds")
	if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, filepath.FromSlash(TaskFilesFolder(garden, other.ID)), "_assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, filepath.FromSlash(TaskFilesFolder(garden, other.ID)), "_assets", "map.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	moveWithYes(t, wk, "alice", other.ID, "yard/plots")
	e := movedOutOf(t, wk, "bob", "garden/beds")[0]
	_, missing, err := wk.RestoreMovedOut(AsUser("bob"), "garden/beds", e.ID, "")
	if err != nil || !slices.Equal(missing, []string{"“Reap”: _assets/map.txt"}) {
		t.Errorf("without git the restore says missing %v (%v)", missing, err)
	}
	if said := MovedOutMissing(missing); !strings.Contains(said, "_assets/map.txt") {
		t.Errorf("the restorer is told %q", said)
	}
}

// Killed mid-move, after Moved out was written and before the task left,
// the entry stays beside the task that is still there, as beside a task
// moved back: no task is ever gone with nothing kept. Killed mid-restore,
// after the task was written and before its entry went, a restore of it
// again makes a second copy, never none, and takes the entry out.
func TestAKillMidMoveOrMidRestoreLosesNoTask(t *testing.T) {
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
	if e := onlyEntry(t, wk, "alice", "board"); e.Title != "Sow" || !e.CanRemove {
		t.Errorf("after a move cut off, Moved out: %+v", e)
	}

	other := newTestTask(t, wk, "alice", "Reap", false, "list", "later")
	moveWithYes(t, wk, "alice", other.ID, "garden/beds")
	kept := wk.movedOutPath(taskmodel.SharedOwner)
	entry, err := os.ReadFile(kept)
	if err != nil {
		t.Fatal(err)
	}
	e := movedOutOf(t, wk, "alice", "later")[0]
	if _, _, err := wk.RestoreMovedOut(AsUser("alice"), "later", e.ID, ""); err != nil {
		t.Fatal(err)
	}
	// The kill: the task written, the entry still there.
	if err := os.WriteFile(kept, entry, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := wk.RestoreMovedOut(AsUser("alice"), "later", e.ID, ""); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(wk.TaskFiles.PathIn(taskmodel.SharedOwner, "later", "tasks.json"))
	if n := strings.Count(string(raw), `"title": "Reap"`); err != nil || n != 2 {
		t.Errorf("after a restore done twice, later's file has %d copies of the task (%v)", n, err)
	}
	if got := movedOutOf(t, wk, "alice", "later"); len(got) != 0 {
		t.Errorf("after the second restore, Moved out keeps it: %+v", got)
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
	if got := movedOutOf(t, wk, "alice", "garden/beds"); len(got) != 0 {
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
			if got := movedOutOf(t, wk, "alice", "board"); len(got) != 0 {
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
	if got := movedOutOf(t, wk, "alice", "board"); len(got) != 1 {
		t.Errorf("after three moves out and back, board keeps %d entries", len(got))
	}
	data := JSONObj{}
	data.Set("title", "Sow early")
	if _, err := wk.UpdateTask(AsUser("alice"), task.ID, data, ""); err != nil {
		t.Fatal(err)
	}
	moveWithYes(t, wk, "alice", task.ID, "garden/beds")
	if got := movedOutOf(t, wk, "alice", "board"); len(got) != 2 || got[0].Title != "Sow early" {
		t.Errorf("after a change and a move out, board keeps %+v", got)
	}
}

// A space's Moved out keeps at most movedOutMost entries: a move out of a
// space whose Moved out is full is refused before its question, a list's
// too, saying an owner removes entries first, and nothing is written, no
// entry dropped; one entry removed, the move is asked again.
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
		if err == nil || errors.As(err, &ask) || !strings.Contains(err.Error(), "An owner of the space removes entries under Moved out first") {
			t.Errorf("%s: %v", name, err)
		}
		if strings.Contains(err.Error(), "garden") {
			t.Errorf("%s: the refusal names the space it would enter: %v", name, err)
		}
	}
	if raw, _ := os.ReadFile(path); string(raw) != string(full) {
		t.Errorf("a refused move changed Moved out")
	}
	if err := wk.RemoveMovedOut(AsUser("alice"), "board", movedOutOf(t, wk, "alice", "board")[0].ID, ""); err != nil {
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
// for its user. Its space's owners (and who made a task that moved alone)
// take an entry out for good; a member who writes, no.
func TestMovedOutOfAPersonalSpaceAndTakenOut(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	task := newTestTask(t, wk, "alice", "Sow", true)
	moveWithYes(t, wk, "alice", task.ID, "garden/beds")
	if e := onlyEntry(t, wk, "alice", "private/own"); e.Title != "Sow" || !e.CanRemove {
		t.Errorf("alice's own: %+v", e)
	}
	made := newTestTask(t, wk, "alice", "Reap", false, "list", "garden/beds")
	moveWithYes(t, wk, "alice", made.ID, "yard/plots")
	e := onlyEntry(t, wk, "bob", "garden/beds")
	if e.CanRemove {
		t.Errorf("bob, who writes in garden and made nothing, may take it out")
	}
	if err := wk.RemoveMovedOut(AsUser("bob"), "garden/beds", e.ID, ""); err == nil {
		t.Errorf("bob took it out")
	}
	if err := wk.RemoveMovedOut(AsUser("alice"), "garden/beds", e.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got := movedOutOf(t, wk, "bob", "garden/beds"); len(got) != 0 {
		t.Errorf("after alice took it out: %+v", got)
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
