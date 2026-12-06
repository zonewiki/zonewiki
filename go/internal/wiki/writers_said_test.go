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
