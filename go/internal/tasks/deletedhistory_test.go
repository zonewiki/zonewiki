package tasks

import (
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// The task files are taken as checked only where the history says that
// none differs from what is committed and no commit since the mark's
// changed one: a failed status, look at the newest commit or log (asked
// where a page was committed since) says neither.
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
	for _, fails := range []string{"status", "HEAD^{commit}", "--date-order"} {
		if fails == "--date-order" {
			page := filepath.Join(cn.Cfg.Data, "main", "since.md")
			accesstest.ByHandAt(t, cn.Access, page, "# Since\n")
			if err := storeCommit(t, cn, "alice", "Add a page", page); err != nil {
				t.Fatal(err)
			}
			if !tasksAllChecked(cn) {
				t.Fatal("not checked after a page's commit")
			}
		}
		t.Run(fails, func(t *testing.T) {
			plaintest.FailingGit(t, fails)
			if tasksAllChecked(cn) {
				t.Error("checked")
			}
		})
	}
}
