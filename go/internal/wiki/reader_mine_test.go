package wiki

import (
	"testing"

	"zonewiki/internal/taskmodel"
)

// A decision, not fixed (roles-people r1): a task given to bob, who reads
// the space x alone now, counts as no one's (AssigneeGone: Unassigned,
// @none, the backlog), and is still in bob's My tasks (InMine asks only the
// name), where he can change nothing of it. Copy into go/internal/wiki/ to
// run; it fails while My tasks keeps it.
func TestAReadersTaskThatCountsAsNoOnesIsNotInTheirMyTasks(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "x", "members = frank:owns\n")
	wk.Settings().spaces.space("x").list = memberList{made: true, reads: true, users: map[string]SpaceRole{
		"bob": SpaceReads, "frank": SpaceOwns,
	}}
	task := &Task{Owner: taskmodel.SpaceOwner("x"), List: "todo", Assignee: "bob"}
	if !wk.AssigneeGone(task) {
		t.Fatal("bob's task of x is his, though he reads x alone")
	}
	mine := wk.MineFilter(AsUser("bob"), map[string]ListInfo{})
	if mine(task) {
		t.Error("a task that counts as no one's is in bob's My tasks")
	}
}
