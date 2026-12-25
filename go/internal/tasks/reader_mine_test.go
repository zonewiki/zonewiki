package tasks

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// A decision, not fixed (roles-people r1): a task given to bob, who reads
// the space x alone now, counts as no one's (AssigneeGone: Unassigned,
// @none, the backlog), and is still in bob's My tasks (InMine asks only the
// name), where he can change nothing of it. Copy into go/internal/wiki/ to
// run; it fails while My tasks keeps it.
func TestAReadersTaskThatCountsAsNoOnesIsNotInTheirMyTasks(t *testing.T) {
	cn := spacesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "x", "members = bob:reads, frank:owns\n")
	task := &access.Task{Owner: taskmodel.SpaceOwner("x"), List: "todo", Assignee: "bob"}
	if !cn.AssigneeGone(task) {
		t.Fatal("bob's task of x is his, though he reads x alone")
	}
	mine := cn.MineFilter(access.AsUser("bob"), map[string]tasksyntax.ListInfo{})
	if mine(task) {
		t.Error("a task that counts as no one's is in bob's My tasks")
	}
}
