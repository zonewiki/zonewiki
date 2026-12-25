package tasks

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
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

// A task of a space is given to who writes there: one who reads it alone
// is refused, the space unnamed in sharing mode (Unlisted), and a task given to them counts as no one's; a list's view
// says who writes in its space (WritersSaid), as its readers still see it.
func TestATaskIsGivenToWhoWritesInItsSpace(t *testing.T) {
	cn := spacesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "x", "members = frank:owns, alice:reads, bob:writes\n")
	accesstest.WriteSpace(t, cn.Access, place.MainSpaceFile, "members = everyone:reads, alice:writes, frank:writes\n")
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
		if r, ok := refusal.RefusalOf(err); ok && !strings.Contains(r.Unlisted().String(), " the space (hidden): ") {
			t.Errorf("sharing: giving a task of x to %s: %q", who, r.Unlisted())
		}
	}
	// Who doesn't see the space (any more) is refused, told neither its label
	// nor who is in it.
	for _, who := range []string{"alice", "bob", "frank"} {
		err := cn.ApplyAssignee(access.AsUser("dana"), &access.Task{Owner: owner, List: "todo"}, jsonobj.Obj{"assignee": json.RawMessage(`"` + who + `"`)})
		if got, want := fmt.Sprint(err), access.MsgReadOnly.With().String(); got != want {
			t.Errorf("dana, not in x, gives a task of it to %s: %q, want %q", who, got, want)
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

// What an assistant is told of a task's assignee in the task's space is
// told to who sees the space alone: a task read before its user was taken
// off says no more than its name.
func TestAnAssigneesPlaceIsToldToWhoSeesTheSpace(t *testing.T) {
	cn := spacesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "x", "members = frank:owns, alice:reads, bob:writes\n")
	for _, c := range []struct{ user, assignee, want string }{
		{"frank", "alice", " (who only reads its space now: it counts as no one's)"},
		{"frank", "dana", " (who doesn't see its list anymore: it counts as no one's)"},
		{"frank", "bob", ""},
		{"frank", "frank", " (the user)"},
		{"frank", "nobody", " (who can no longer be given tasks: it counts as no one's)"},
		{"dana", "alice", ""},
		{"dana", "bob", ""},
	} {
		task := &access.Task{Owner: taskmodel.SpaceOwner("x"), List: "todo", Assignee: c.assignee}
		if got := cn.AssigneeNote(task, access.AsUser(c.user)); got != c.want {
			t.Errorf("%s is told of %s: %q, want %q", c.user, c.assignee, got, c.want)
		}
	}
}
