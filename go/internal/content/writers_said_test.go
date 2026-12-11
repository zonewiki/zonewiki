package content

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/tasksyntax"

	"zonewiki/internal/taskmodel"
)

// A private task is its user's own whatever name a file edited by hand
// left on it: it stays in their My tasks, as the browser keeps it
// (TasksCore.inMine asks no assignee of a private task).
func TestAPrivateTaskWithANameOnItStaysInItsUsersMyTasks(t *testing.T) {
	cn := spacesWiki(t)
	task := &access.Task{Owner: taskmodel.UserOwner("alice"), Assignee: "bob"}
	if !cn.MineFilter(access.AsUser("alice"), map[string]tasksyntax.ListInfo{})(task) {
		t.Error("alice's private task is out of her My tasks for the name bob on it")
	}
}

// Who writes in a space comes for every space whose tasks the user sees,
// an ended one's too: there AssigneeGone still asks its roles, and the
// browser takes a space it isn't told of as one where all write.
func TestWhoWritesIsSaidOfAnEndedSpaceToo(t *testing.T) {
	cn := spacesWiki(t)
	writeSpace(t, cn, "x", "members = alice:reads, bob:writes, frank:owns\nended = yes\n")
	if !cn.AssigneeGone(&access.Task{Owner: taskmodel.SpaceOwner("x"), List: "todo", Assignee: "alice"}) {
		t.Fatal("alice's task of the ended x is hers, though she reads x alone")
	}
	if _, ok := cn.WritersSaid(access.AsUser("bob"))["x"]; !ok {
		t.Error("bob isn't told who writes in the ended x: his browser counts alice's task as hers")
	}
}
