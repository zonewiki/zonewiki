package tasks

import (
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// The task undo's order of the latest versions, and a task file as the
// newest version has it, are an error where the history can't give them
// (never no versions, never a file new since); a task file not in the
// newest version is "" and ok. It changes PATH: no t.Parallel().
func TestUndoHistoryTaskReadsFailClosed(t *testing.T) {
	storetest.OnDiskOnly(t, "the task file at git's HEAD, and git's reads failing; SQLite's case: TestOnSQLiteUndoHistoryTaskReadsFailClosed")
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	newTestTask(t, ph, cn, "alice", "first", false)
	sha := headSHA(t, cn, "main")
	rel := undoHistoryTaskFile(t, cn, sha, "first")
	if at, err := cn.undoOrder("main"); err != nil || len(at) == 0 || at[storage.VersionAt{Store: "main", ID: storage.Version(sha)}] != 0 {
		t.Fatalf("%v %v", at, err)
	}
	if text, ok := cn.taskFileAtHead(rel); !ok || !strings.Contains(text, "first") {
		t.Fatalf("%q: %q %v", rel, text, ok)
	}
	if text, ok := cn.taskFileAtHead(layouttest.Tasks(layouttest.Main, "none.json")); !ok || text != "" {
		t.Errorf("a file new since: %q %v", text, ok)
	}
	t.Run("log", func(t *testing.T) {
		plaintest.FailingGit(t, "--date-order")
		if at, err := cn.undoOrder("main"); err == nil {
			t.Errorf("no error: %v", at)
		}
	})
	t.Run("text", func(t *testing.T) {
		plaintest.FailingGit(t, "cat-file")
		if text, ok := cn.taskFileAtHead(rel); ok {
			t.Errorf("read: %q", text)
		}
	})
}
