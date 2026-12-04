package wiki

import (
	"strings"
	"testing"
	"zonewiki/internal/taskmodel"
)

// A space's list deleted with no list named for its tasks: they stay in the
// space, in its own list general, made there for them; never in the main
// space's, where everyone in the main space reads them. The commit, which
// writes nothing outside the space, is no change of an outsider's.
func TestASpacesListDeletedKeepsItsTasksInItsSpace(t *testing.T) {
	wk := importOpWiki(t)
	if _, err := wk.CreateListOp(AsUser("alice"), "devplans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	task := newTestTask(t, wk, "alice", "Buy the quokkazeph company", false, "list", "devplans")
	if _, err := wk.DeleteListOp(AsUser("alice"), "devplans", "", false, false, "", ""); err != nil {
		t.Fatal(err)
	}
	dev := taskmodel.GroupOwner("dev")
	if got := openByID(wk, "alice")[task.ID]; got == nil || got.Owner != dev || got.List != GeneralListName {
		t.Errorf("the task after its list went: %+v", got)
	}
	if got := openByID(wk, "bob")[task.ID]; got != nil {
		t.Errorf("bob, outside the space, sees its task in list %q of owner %q", got.List, got.Owner)
	}
	if wk.TaskFiles.ReadLists(dev).Find(GeneralListName) == nil || wk.TaskFiles.ReadLists(taskmodel.SharedOwner).Find(GeneralListName) != nil {
		t.Error("general is made in the main space, or not in the space")
	}
	if l, ok := wk.TaskLists(AsUser("alice"))[GeneralListName]; !ok || l.Owner != dev {
		t.Errorf("alice's general: %+v", l)
	}
	for _, e := range wk.WikiChanges(AsUser("bob"), ChangesOf{}, 100) {
		if strings.Contains(e.Msg, "devplans") || strings.Contains(e.Msg, "quokkazeph") {
			t.Errorf("bob's Changes say %q", e.Msg)
		}
	}
}

// Into a list of another space by name the tasks go as a move does; the
// commit, which bob sees for the tasks it brings into the main space,
// doesn't name the list that was the space's, though no list has that
// name any more.
func TestASpacesListDeletedIntoTheMainSpaceKeepsItsNameInTheSpace(t *testing.T) {
	wk := importOpWiki(t)
	if _, err := wk.CreateListOp(AsUser("alice"), "devplans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	mustList(t, wk, "alice", "board", false)
	task := newTestTask(t, wk, "alice", "Plan the year", false, "list", "devplans")
	if _, err := wk.DeleteListOp(AsUser("alice"), "devplans", "board", false, false, "", ""); err != nil {
		t.Fatal(err)
	}
	if got := openByID(wk, "bob")[task.ID]; got == nil || got.List != "board" {
		t.Fatalf("the task in board: %+v", got)
	}
	seen := false
	for _, e := range wk.WikiChanges(AsUser("bob"), ChangesOf{}, 100) {
		if strings.Contains(e.Msg, "devplans") {
			t.Errorf("bob's Changes say %q", e.Msg)
		}
		seen = seen || strings.Contains(e.Msg, "list")
	}
	if !seen {
		t.Error("bob's Changes have no word of the list")
	}
	found := false
	for _, e := range wk.WikiChanges(AsUser("alice"), ChangesOf{}, 100) {
		found = found || strings.Contains(e.Msg, "Delete list #devplans")
	}
	if !found {
		t.Error("alice, in the space, isn't told the list's name")
	}
}

// A space's list general can't be made while a list of another place has
// that name (a list's name is one across the spaces): then a list of the
// space is deleted only with a list named for its tasks, and nothing moves.
func TestASpacesListDeleteWithGeneralTakenNamesTheList(t *testing.T) {
	wk := importOpWiki(t)
	mustList(t, wk, "alice", GeneralListName, false)
	if _, err := wk.CreateListOp(AsUser("alice"), "devplans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	task := newTestTask(t, wk, "alice", "Plan the year", false, "list", "devplans")
	if _, err := wk.DeleteListOp(AsUser("alice"), "devplans", "", false, false, "", ""); !refusedWith(err, RefusedInvalid) {
		t.Errorf("deleted with general taken: %v", err)
	}
	if got := openByID(wk, "alice")[task.ID]; got == nil || got.List != "devplans" || got.Owner != taskmodel.GroupOwner("dev") {
		t.Errorf("the task moved: %+v", got)
	}
	// An empty list goes all the same.
	if _, err := wk.CreateListOp(AsUser("alice"), "empty", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.DeleteListOp(AsUser("alice"), "empty", "", false, false, "", ""); err != nil {
		t.Errorf("an empty list: %v", err)
	}
}

// Ending a space whose lists were deleted leaves none of its tasks outside
// it: they are in its general, which goes only with a list named for them.
func TestEndingASpaceWhoseListsWentLeavesItsTasksInIt(t *testing.T) {
	wk := opsWiki(t)
	writeSpace(t, wk, "dev", "members = alice:owns, @dev:writes\n")
	alice := AsUser("alice")
	if _, err := wk.CreateListOp(alice, "beds", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	task := newTestTask(t, wk, "alice", "Dig the zebrawombat bed", false, "list", "beds")
	if _, err := wk.DeleteListOp(alice, "beds", "", false, false, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.DeleteListOp(alice, GeneralListName, "", false, false, "", ""); !refusedWith(err, RefusedInvalid) {
		t.Errorf("the space's general, which alice manages as she did beds, went with its tasks and no list named: %v", err)
	}
	if _, err := endIt(t, wk, alice, "dev", SpacePagesDelete, "", ""); err == nil || !strings.Contains(err.Error(), "#"+GeneralListName) {
		t.Errorf("ended with a list left: %v", err)
	}
	for _, who := range []string{"frank", "bob"} {
		if got := openByID(wk, who)[task.ID]; got != nil {
			t.Errorf("%s sees the space's task: %+v", who, got)
		}
	}
	got := openByID(wk, "alice")[task.ID]
	if got == nil || got.Owner != taskmodel.GroupOwner("dev") {
		t.Errorf("the task left the space: %+v", got)
	}
}
