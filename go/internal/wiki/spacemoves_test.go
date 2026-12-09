package wiki

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// taskMoveWiki: alice (in dev), bob and carol, editors, and vera, a viewer;
// the spaces garden (alice owns it, bob writes), yard (alice and carol
// write) and wide (everyone writes); a list in each, board and later in
// the main space, devboard in dev, and alice's private own.
func taskMoveWiki(t *testing.T) *Wiki {
	t.Helper()
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	wk, _ := configWiki(t, user("alice", "groups = dev\n")+user("bob", "")+user("carol", "")+user("vera", "role = viewer\n"))
	writeSpace(t, wk, "garden", "members = alice:owns, bob:writes\n")
	writeSpace(t, wk, "yard", "members = alice:writes, carol:writes\n")
	writeSpace(t, wk, "wide", "members = everyone:writes\n")
	for _, l := range []struct{ name, space string }{{"board", ""}, {"later", ""}, {"devboard", "dev"}, {"beds", "garden"}, {"plots", "yard"}, {"all", "wide"}} {
		if _, err := wk.CreateListOp(access.AsUser("alice"), l.name, false, false, l.space, ""); err != nil {
			t.Fatal(err)
		}
	}
	ownList(t, wk, "alice")
	return wk
}

// moveTask: the task id moved to the list to by user, with confirm ("":
// none); the error the write answers.
func moveTask(wk *Wiki, user, id, to, confirm string) error {
	data := JSONObj{}
	data.Set("list", to)
	if confirm != "" {
		data.Set("confirm", confirm)
	}
	_, err := wk.UpdateTask(access.AsUser(user), id, data, "")
	return err
}

// question: the question err asks, "" for none.
func question(err error) string {
	var ask *AskError
	if errors.As(err, &ask) {
		return ask.Text()
	}
	return ""
}

// A task moved to a list of another space is asked first, in the page
// question's words: who no longer sees it, who sees it for the first time,
// or that the same people see it there; into and out of a personal space,
// from the main space to a made one and back. A move within a space asks
// nothing, and a shared task never goes private.
func TestATaskMovedToAnotherSpaceIsAskedFirst(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	for _, c := range []struct{ from, to, want string }{
		{"board", "garden/beds", "carol and vera will no longer see “Sow”, moved out of the main space: in garden, alice and bob see it."},
		{"garden/beds", "board", "“Sow” will be seen by everyone and admins (the main space). Now alice and bob see it. New to it: carol and vera."},
		{"garden/beds", "yard/plots", "bob will no longer see “Sow”, moved out of garden, and carol will: in yard, alice and carol see it."},
		{"board", "wide/all", "“Sow” moves to wide, and the same people see it there: everyone sees it, as everyone and admins see it now."},
		{"private/own", "board", "“Sow” will be seen by everyone and admins (the main space). Now alice sees it. New to it: bob, carol and vera."},
		{"board", "dev/devboard", "bob, carol and vera will no longer see “Sow”, moved out of the main space: in dev, @dev sees it."},
	} {
		task := newTestTask(t, wk, "alice", "Sow", false, "list", c.from)
		if got := question(moveTask(wk, "alice", task.ID, c.to, "")); got != c.want {
			t.Errorf("%s → %s asks:\n  %q\nwant\n  %q", c.from, c.to, got, c.want)
		}
		if openByID(wk, "alice")[task.ID].List != tasksyntax.ParseListAddress(c.from).Name {
			t.Errorf("%s → %s moved without its yes", c.from, c.to)
		}
	}
	task := newTestTask(t, wk, "alice", "Sow", false, "list", "board")
	if err := moveTask(wk, "alice", task.ID, "later", ""); err != nil {
		t.Errorf("within the main space: %v", err)
	}
	if err := moveTask(wk, "alice", task.ID, "private/own", ""); question(err) != "" || err == nil {
		t.Errorf("a shared task into a private list: %v", err)
	}
}

// The yes moves it, by whoever writes in both spaces: bob, who neither made
// the task nor owns a space, moves alice's task out of garden to fewer
// people. A yes is to the move it was given for: not to another task's,
// not to another list's, not once a member list changed since.
func TestAYesIsToTheMoveItAnswers(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	one := newTestTask(t, wk, "alice", "Sow", false, "list", "garden/beds")
	two := newTestTask(t, wk, "alice", "Reap", false, "list", "garden/beds")
	yes := confirmOf(t, moveTask(wk, "bob", one.ID, "board", ""), "board")
	if err := moveTask(wk, "bob", two.ID, "board", yes); question(err) == "" {
		t.Errorf("one task's yes moved another: %v", err)
	}
	if err := moveTask(wk, "bob", one.ID, "later", strings.Replace(yes, "board#", "later#", 1)); question(err) == "" {
		t.Errorf("a yes to board moved it to later: %v", err)
	}
	writeSpace(t, wk, "garden", "members = alice:owns, bob:writes, carol:writes\n")
	if err := moveTask(wk, "bob", one.ID, "board", yes); question(err) == "" {
		t.Errorf("a yes from before carol joined moved it: %v", err)
	}
	yes = confirmOf(t, moveTask(wk, "bob", one.ID, "board", ""), "board")
	if err := moveTask(wk, "bob", one.ID, "board", yes); err != nil {
		t.Fatal(err)
	}
	if got := openByID(wk, "carol")[one.ID]; got == nil || got.List != "board" || got.Owner != taskmodel.SharedOwner {
		t.Errorf("after the yes: %+v", got)
	}
}

// A move between spaces is a write of its own: one that also changes the
// task's comments is refused, so nothing the space it leaves holds of it
// is changed by the write that takes it out.
func TestAMoveBetweenSpacesChangesNoComments(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	task := newTestTask(t, wk, "alice", "Sow", false, "list", "garden/beds")
	if _, err := wk.AddComment(access.AsUser("alice"), task.ID, "Soak them first", "Comment"); err != nil {
		t.Fatal(err)
	}
	yes := confirmOf(t, moveTask(wk, "alice", task.ID, "board", ""), "board")
	data := JSONObj{}
	data.Set("list", "board")
	data.Set("confirm", yes)
	data.Set("comments", []any{})
	if _, err := wk.UpdateTask(access.AsUser("alice"), task.ID, data, ""); !refusedWith(err, refusal.RefusedInvalid) {
		t.Errorf("moved and its comments changed in one write: %v", err)
	}
	if got := openByID(wk, "alice")[task.ID]; got.List != "beds" || len(got.Comments) != 1 {
		t.Errorf("after the refusal: %+v", got)
	}
}

// Where a task may go says nothing of the spaces the mover isn't in: a
// list of one is no list, as one of a space that doesn't exist, with a yes
// or without. A viewer, who writes nowhere, moves nothing.
func TestAMoveIntoASpaceTheMoverIsntInIsToNoList(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	task := newTestTask(t, wk, "alice", "Sow", false, "list", "garden/beds")
	var said []string
	for _, to := range []string{"yard/plots", "dev/devboard", "nowhere/plots"} {
		for _, confirm := range []string{"", to + "#000000000000"} {
			err := moveTask(wk, "bob", task.ID, to, confirm)
			rf, ok := refusal.RefusalOf(err)
			if !ok || rf.Kind != refusal.RefusedNotFound && rf.Kind != refusal.RefusedInvalid {
				t.Errorf("bob → %s: %v", to, err)
				continue
			}
			said = append(said, strings.Replace(rf.Text(), to, "X", 1))
		}
	}
	for _, s := range said[1:] {
		if s != said[0] {
			t.Errorf("the answers differ: %q", said)
			break
		}
	}
	if err := moveTask(wk, "vera", task.ID, "board", ""); err == nil || question(err) != "" {
		t.Errorf("vera moved it, or was asked: %v", err)
	}
}

// A connection given only some of its user's spaces moves nothing into
// another one, and an ended space takes nothing in: both answer as a
// space that doesn't exist, with a yes or without, and name nothing of it.
func TestAMoveIntoASpaceNotGivenOrEndedIsToNoList(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	writeSpace(t, wk, "shed", "members = alice:writes, bob:writes\n")
	if _, err := wk.CreateListOp(access.AsUser("alice"), "tools", false, false, "shed", ""); err != nil {
		t.Fatal(err)
	}
	writeSpace(t, wk, "shed", "members = alice:writes, bob:writes\nended = yes\n")
	task := newTestTask(t, wk, "alice", "Sow", false, "list", "garden/beds")
	limited := access.AsUser("alice").WithSpaces([]string{"main", "garden"})
	var said []string
	for _, c := range []struct {
		who access.Asker
		to  string
	}{{limited, "yard/plots"}, {access.AsUser("alice"), "shed/tools"}, {access.AsUser("alice"), "nowhere/plots"}} {
		for _, confirm := range []string{"", c.to + "#000000000000"} {
			data := JSONObj{}
			data.Set("list", c.to)
			if confirm != "" {
				data.Set("confirm", confirm)
			}
			_, err := wk.UpdateTask(c.who, task.ID, data, "")
			rf, ok := refusal.RefusalOf(err)
			if !ok || rf.Kind != refusal.RefusedNotFound && rf.Kind != refusal.RefusedInvalid {
				t.Errorf("→ %s: %v", c.to, err)
				continue
			}
			said = append(said, strings.Replace(rf.Text(), c.to, "X", 1))
		}
	}
	for _, s := range said[1:] {
		if s != said[0] {
			t.Errorf("the answers differ: %q", said)
			break
		}
	}
	if openByID(wk, "alice")[task.ID].List != "beds" {
		t.Error("it moved")
	}
	// The limited connection still moves it within what it was given.
	data := JSONObj{}
	data.Set("list", "board")
	if _, err := wk.UpdateTask(limited, task.ID, data, ""); question(err) == "" {
		t.Errorf("garden → board: %v", err)
	}
}

// Without users there is one space: nothing to ask.
func TestWithoutUsersAMoveAsksNothing(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, nil)
	mustList(t, wk, "", "board", false)
	mustList(t, wk, "", "later", false)
	task := newTestTask(t, wk, "", "Sow", false, "list", "board")
	if err := moveTask(wk, "", task.ID, "later", ""); err != nil {
		t.Error(err)
	}
}

// A list moves to another space as a task does: asked first with who
// gains and who loses it, by who manages it; its yes is to the list and the
// tasks it takes along, so one more task asks again. Make shared… (out of
// the personal space) and Delete… into a list of another space ask the
// same.
func TestAListMovedToAnotherSpaceIsAskedFirst(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	newTestTask(t, wk, "alice", "Sow", false, "list", "garden/beds")
	_, err := wk.SetListPlaceOp(access.AsUser("alice"), "garden/beds", "", "", "")
	if want := "the list “beds” will be seen by everyone and admins (the main space). Now alice and bob see it. New to it: carol and vera."; question(err) != want {
		t.Errorf("the list's move asks %q", question(err))
	}
	yes := askDigest(t, err)
	newTestTask(t, wk, "bob", "Reap", false, "list", "garden/beds")
	if _, err := wk.SetListPlaceOp(access.AsUser("alice"), "garden/beds", "", yes, ""); question(err) == "" {
		t.Errorf("a yes from before a task came moved the list: %v", err)
	}
	_, err = wk.SetListPlaceOp(access.AsUser("alice"), "garden/beds", "", "", "")
	if ref, err := wk.SetListPlaceOp(access.AsUser("alice"), "garden/beds", "", askDigest(t, err), ""); err != nil || ref != "beds" {
		t.Fatalf("moved: %q, %v", ref, err)
	}
	if got := len(wk.TaskFiles.Open(access.AsUser("carol"))); got != 2 {
		t.Errorf("carol sees %d tasks", got)
	}

	mustList(t, wk, "alice", "mine", true)
	newTestTask(t, wk, "alice", "Mine", false, "list", "private/mine")
	_, err = wk.ShareListOp(access.AsUser("alice"), "private/mine", "yard", "", "")
	if want := "the list “mine” will be seen by alice and carol (yard). Now alice sees it. New to it: carol."; question(err) != want {
		t.Errorf("Make shared… asks %q", question(err))
	}
	if _, err := wk.ShareListOp(access.AsUser("alice"), "private/mine", "yard", askDigest(t, err), ""); err != nil {
		t.Fatal(err)
	}

	_, err = wk.DeleteListOp(access.AsUser("alice"), "yard/mine", "board", false, "", "")
	if want := "every task of “mine” will be seen by everyone and admins (the main space). Now alice and carol see it. New to it: bob and vera."; question(err) != want {
		t.Errorf("Delete… into the main space asks %q", question(err))
	}
	if _, err := wk.DeleteListOp(access.AsUser("alice"), "yard/mine", "board", false, askDigest(t, err), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.DeleteListOp(access.AsUser("alice"), "later", "board", false, "", ""); err != nil {
		t.Errorf("Delete… within the main space: %v", err)
	}
}

// A list goes only where who moves it writes: a space they aren't in is
// refused as one that doesn't exist.
func TestAListGoesOnlyWhereItsMoverWrites(t *testing.T) {
	t.Parallel()
	wk := taskMoveWiki(t)
	writeSpace(t, wk, "garden", "members = alice:owns, bob:owns\n")
	_, read := wk.SetListPlaceOp(access.AsUser("bob"), "garden/beds", "yard", "", "")
	_, out := wk.SetListPlaceOp(access.AsUser("bob"), "garden/beds", "nowhere", "", "")
	rr, ok1 := refusal.RefusalOf(read)
	ro, ok2 := refusal.RefusalOf(out)
	if !ok1 || !ok2 || strings.Replace(rr.Text(), "yard", "X", 1) != strings.Replace(ro.Text(), "nowhere", "X", 1) || rr.Kind != ro.Kind {
		t.Errorf("into yard, which bob isn't in: %v; into nowhere, which isn't there: %v", read, out)
	}
}

// An undo that would put a task back into another space is refused: a
// move between spaces is asked first, which an undo can't.
func TestAnUndoMovesNoTaskBetweenSpaces(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	if _, err := wk.CreateListOp(access.AsUser("alice"), "devboard", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	mustList(t, wk, "alice", "board", false)
	task := newTestTask(t, wk, "alice", "Sow", false, "list", "board")
	yes := confirmOf(t, moveTask(wk, "alice", task.ID, "dev/devboard", ""), "dev/devboard")
	if err := moveTask(wk, "alice", task.ID, "dev/devboard", yes); err != nil {
		t.Fatal(err)
	}
	offered := func(sha string) bool {
		entries := must(wk.WikiChanges(access.AsUser("alice"), ChangesOf{}, 50))
		return wk.UndoOffers(access.AsUser("alice"), entries, wk.TasksOfChanges(access.AsUser("alice"), entries, false))[sha].Undo != ""
	}
	if offered(headSHA(t, wk)) {
		t.Error("Changes offers to undo the move, which is refused")
	}
	if _, err := wk.UndoChangesOp(access.AsUser("alice"), []string{headSHA(t, wk)}, "", nil); err == nil || !strings.Contains(err.Error(), "another space") {
		t.Errorf("the move undone: %v", err)
	}
	if got := openByID(wk, "alice")[task.ID]; got.List != "devboard" {
		t.Errorf("after the undo: %+v", got)
	}
	// Edited in dev and moved back: an undo of the move back, alone or
	// with the edit, would take the task out of the main space again.
	data := JSONObj{}
	data.Set("title", "Sow in dev")
	if _, err := wk.UpdateTask(access.AsUser("alice"), task.ID, data, ""); err != nil {
		t.Fatal(err)
	}
	edit := headSHA(t, wk)
	if err := moveTask(wk, "alice", task.ID, "board", confirmOf(t, moveTask(wk, "alice", task.ID, "board", ""), "board")); err != nil {
		t.Fatal(err)
	}
	if offered(headSHA(t, wk)) {
		t.Error("Changes offers to undo the move back, which is refused")
	}
	for _, shas := range [][]string{{headSHA(t, wk)}, {edit, headSHA(t, wk)}} {
		if _, err := wk.UndoChangesOp(access.AsUser("alice"), shas, "", nil); err == nil || !strings.Contains(err.Error(), "another space") {
			t.Errorf("%d undone: %v", len(shas), err)
		}
		if got := openByID(wk, "alice")[task.ID]; got.List != "board" || got.Title != "Sow in dev" {
			t.Errorf("after the undo of %d: %+v", len(shas), got)
		}
	}
}

// A write that moves a task to another space says so in its commit's words
// and in the task's history, the move first, whatever else it changes
// (here it completes the task too); no space named in either, as both
// spaces read the commit. Within one space a write says nothing of it.
func TestAMoveBetweenSpacesIsSaidWhateverElseTheWriteDoes(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := taskMoveWiki(t)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	subject := func() string { return strings.TrimSpace(wk.RunGit("log", "-1", "--format=%s").Stdout) }
	moved := func(task *access.Task) int {
		n := 0
		for _, e := range task.History {
			if e.Event == "moved" {
				n++
			}
		}
		return n
	}
	task := newTestTask(t, wk, "alice", "Sow", false, "list", "board")
	data := JSONObj{}
	data.Set("list", "garden/beds")
	data.Set("completed", true)
	data.Set("confirm", confirmOf(t, moveTask(wk, "alice", task.ID, "garden/beds", ""), "garden/beds"))
	done, err := wk.UpdateTask(access.AsUser("alice"), task.ID, data, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := subject(); got != "Move task to another space and complete task" {
		t.Errorf("the commit says %q", got)
	}
	if moved(done) != 1 {
		t.Errorf("its history has %d moves", moved(done))
	}
	other := newTestTask(t, wk, "alice", "Rake", false, "list", "board")
	if err := moveTask(wk, "alice", other.ID, "later", ""); err != nil {
		t.Fatal(err)
	}
	if got := subject(); got != "Update task" || moved(openByID(wk, "alice")[other.ID]) != 0 {
		t.Errorf("within one space: %q", got)
	}
}

// A _tasks/movedout.json left in a space by moves of before is read by no
// write: a list's rename, a task's move out of the space, a list's move
// and a list deleted into another space go through (asked first), whether
// the file lists a thousand entries or can't be read at all, and it is
// left as it was.
func TestAMovedOutFileLeftFromBeforeStopsNoMove(t *testing.T) {
	t.Parallel()
	entry := `{"id":"e","kind":"task","list":"board","left":"board","by":"bob","at":"2026-01-01T00:00:00","tasks":[{"id":"x","title":"Sow"}]}`
	full := `{"entries":[` + strings.Repeat(entry+",", 999) + entry + `]}`
	for name, left := range map[string]string{"full": full, "unreadable": "{not json"} {
		t.Run(name, func(t *testing.T) {
			wk := taskMoveWiki(t)
			path := filepath.Join(wk.TaskFiles.Dir(taskmodel.SharedOwner), "movedout.json")
			if err := os.WriteFile(path, []byte(left), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := wk.RenameListOp(access.AsUser("alice"), "board", "rows", ""); err != nil {
				t.Errorf("the rename: %v", err)
			}
			task := newTestTask(t, wk, "alice", "Sow", false, "list", "rows")
			if err := moveTask(wk, "alice", task.ID, "garden/beds", confirmOf(t, moveTask(wk, "alice", task.ID, "garden/beds", ""), "garden/beds")); err != nil {
				t.Errorf("the task's move: %v", err)
			}
			newTestTask(t, wk, "alice", "Reap", false, "list", "later")
			_, err := wk.DeleteListOp(access.AsUser("alice"), "later", "garden/beds", false, "", "")
			if _, err = wk.DeleteListOp(access.AsUser("alice"), "later", "garden/beds", false, askDigest(t, err), ""); err != nil {
				t.Errorf("the delete into garden: %v", err)
			}
			newTestTask(t, wk, "alice", "Weed", false, "list", "rows")
			_, err = wk.SetListPlaceOp(access.AsUser("alice"), "rows", "yard", "", "")
			if _, err = wk.SetListPlaceOp(access.AsUser("alice"), "rows", "yard", askDigest(t, err), ""); err != nil {
				t.Errorf("the list's move: %v", err)
			}
			if raw, _ := os.ReadFile(path); string(raw) != left {
				t.Errorf("the file was written: %.80s", raw)
			}
		})
	}
}
