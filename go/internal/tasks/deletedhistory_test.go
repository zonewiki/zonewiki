package tasks

import (
	"testing"
	"time"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// The task files are taken as checked only where the history says that
// none differs from what is committed and no commit since the mark's
// changed one: a failed status or log says neither.
func TestTasksAreNotCheckedWhereTheHistoryFails(t *testing.T) {
	storetest.OnDiskOnly(t, "git failing")
	cn := lastCommitsWiki(t)
	TaskMarkDelay = 10 * time.Millisecond
	t.Cleanup(func() { TaskMarkDelay = 3 * time.Second })
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	newTestTask(t, ph, cn, "alice", "Milk", false, "list", "shop")
	cn.SetUpTasks()
	if !tasksAllChecked(cn) {
		t.Fatal("not checked after a start")
	}
	for _, fails := range []string{"status", "--date-order"} {
		t.Run(fails, func(t *testing.T) {
			plaintest.FailingGit(t, fails)
			if tasksAllChecked(cn) {
				t.Error("checked")
			}
		})
	}
}
