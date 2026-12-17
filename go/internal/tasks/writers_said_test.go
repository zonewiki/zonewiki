package tasks

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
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

// A task of a space is given to who writes there: one who reads it alone
// is refused, and a task given to them counts as no one's; a list's view
// says who writes in its space (WritersSaid), as its readers still see it.
func TestATaskIsGivenToWhoWritesInItsSpace(t *testing.T) {
	cn := spacesWiki(t)
	writeSpace(t, cn, "x", "members = frank:owns, alice:reads, bob:writes\n")
	writeSpace(t, cn, place.MainSpaceFile, "members = everyone:reads, alice:writes, frank:writes\n")
	owner, label := taskmodel.SpaceOwner("x"), cn.Access.SpaceLabel(access.SpacePlace("x"))
	for who, gone := range map[string]bool{"alice": true, "bob": false, "frank": false, "dana": true} {
		if got := cn.AssigneeGone(&access.Task{Owner: owner, List: "todo", Assignee: who}); got != gone {
			t.Errorf("a task of x given to %s counts as no one's: %v, want %v", who, got, gone)
		}
	}
	for who, want := range map[string]string{
		"alice": MsgTaskAssigneeReads.With("alice", label, "todo").String(),
		"dana":  MsgTaskAssigneeNotInGroup.With("dana", label, "todo").String(),
		"bob":   "",
	} {
		task := &access.Task{Owner: owner, List: "todo"}
		err := cn.ApplyAssignee(access.AsUser("frank"), task, jsonobj.Obj{"assignee": json.RawMessage(`"` + who + `"`)})
		if got := fmt.Sprint(err); want == "" && err != nil || want != "" && got != want {
			t.Errorf("giving a task of x to %s: %v, want %q", who, err, want)
		}
	}
	l := tasksyntax.ListInfo{Name: "todo", Owner: owner}
	if got := cn.Access.ListMembers(l); !slices.Equal(got, []string{"alice", "bob", "frank"}) {
		t.Errorf("x's list is seen by %v", got)
	}
	// The main space alike; who writes in each, as the browser is told:
	// by the smaller set, readers in x, writers in the main space.
	main := tasksyntax.ListInfo{Name: "todo", Owner: taskmodel.SharedOwner()}
	if got := fmt.Sprint(cn.Access.WritersSaid(access.AsUser("frank"))); got != "map[main:{[alice frank] false} x:{[alice] true}]" {
		t.Errorf("who writes, by space: %s", got)
	}
	if !cn.AssigneeGone(&access.Task{Owner: main.Owner, List: "todo", Assignee: "bob"}) || cn.AssigneeGone(&access.Task{Owner: main.Owner, List: "todo", Assignee: "alice"}) {
		t.Error("a task of the main space given to bob, who reads it alone, is his")
	}
}
