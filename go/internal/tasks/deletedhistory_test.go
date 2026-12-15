package tasks

import (
	"testing"
	"time"
)

// The task files are taken as checked only where the history says that
// none differs from what is committed and no commit since the mark's
// changed one: a failed status or log says neither.
func TestTasksAreNotCheckedWhereTheHistoryFails(t *testing.T) {
	storeOnDiskOnly(t, "git failing")
	cn := lastCommitsWiki(t)
	TaskMarkDelay = 10 * time.Millisecond
	t.Cleanup(func() { TaskMarkDelay = 3 * time.Second })
	mustList(t, cn, "alice", "shop", false)
	newTestTask(t, cn, "alice", "Milk", false, "list", "shop")
	cn.SetUpTasks()
	if !cn.TasksChecked() {
		t.Fatal("not checked after a start")
	}
	for _, fails := range []string{"status", "--date-order"} {
		t.Run(fails, func(t *testing.T) {
			failingGit(t, fails)
			if cn.TasksChecked() {
				t.Error("checked")
			}
		})
	}
}
