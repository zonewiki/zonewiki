package wiki

import (
	"encoding/json"
	"testing"

	"zonewiki/internal/taskmodel"
)

// A private task is its user's own whatever name a file edited by hand
// left on it: it stays in their My tasks, as the browser keeps it
// (TasksCore.inMine asks no assignee of a private task).
func TestAPrivateTaskWithANameOnItStaysInItsUsersMyTasks(t *testing.T) {
	wk := spacesWiki(t)
	task := &Task{Owner: taskmodel.UserOwner("alice"), Assignee: "bob"}
	if !wk.MineFilter(AsUser("alice"), map[string]ListInfo{})(task) {
		t.Error("alice's private task is out of her My tasks for the name bob on it")
	}
}

// A space where no one who can sign in writes (its owner disabled) is said
// with names [], never null, which the browser can't read.
func TestASpaceWhereNoOneWritesIsSaidWithNoNames(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "x", "members = alice:owns\n")
	wk.Settings().spaces.space("x").list = memberList{made: true, reads: true, users: map[string]SpaceRole{
		"alice": SpaceReads, "erin": SpaceOwns,
	}}
	raw, _ := json.Marshal(wk.WritersSaid(AsUser("alice"))["x"])
	if string(raw) != `{"names":[]}` {
		t.Errorf("who writes in x is said as %s", raw)
	}
}

// Who writes in a space comes for every space whose tasks the user sees,
// an ended one's too: there AssigneeGone still asks its roles, and the
// browser takes a space it isn't told of as one where all write.
func TestWhoWritesIsSaidOfAnEndedSpaceToo(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "x", "members = frank:owns, bob:writes\nended = yes\n")
	wk.Settings().spaces.space("x").list = memberList{made: true, reads: true, closed: true, users: map[string]SpaceRole{
		"alice": SpaceReads, "bob": SpaceWrites, "frank": SpaceOwns,
	}}
	if !wk.AssigneeGone(&Task{Owner: taskmodel.SpaceOwner("x"), List: "todo", Assignee: "alice"}) {
		t.Fatal("alice's task of the ended x is hers, though she reads x alone")
	}
	if _, ok := wk.WritersSaid(AsUser("bob"))["x"]; !ok {
		t.Error("bob isn't told who writes in the ended x: his browser counts alice's task as hers")
	}
}
