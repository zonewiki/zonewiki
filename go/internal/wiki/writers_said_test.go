package wiki

import (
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
