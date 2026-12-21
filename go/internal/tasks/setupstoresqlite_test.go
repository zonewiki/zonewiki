package tasks

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// setupStoreWiki: a SQLite wiki with alice, no start's mark of its task
// files there, and the path of the main space's open tasks.
func setupStoreWiki(t *testing.T) (*Tasks, string) {
	t.Helper()
	cn := writersOnSQLiteAs(t, func(s storage.Store) storage.Store { return s })
	withUsers(t, cn, "alice")
	if err := os.Remove(cn.TasksCheckedPath()); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return cn, cn.TaskFiles.OpenPath(taskmodel.SharedOwner())
}

// A start on SQLite reads the task files its mark doesn't vouch for, as
// on git: a shared task put in by hand without a list goes to general.
func TestOnSQLiteAStartFilesATaskWithoutAList(t *testing.T) {
	cn, open := setupStoreWiki(t)
	storeTasksByHand(t, cn, open, &access.Task{ID: "loose1", Title: "Loose", CreatedAt: "2026-01-01T10:00:00"})
	cn.SetUpTasks()
	all, _, err := cn.TaskFiles.OwnerTasksStrict(taskmodel.SharedOwner())
	if err != nil || len(all) != 1 || all[0].ID != "loose1" || all[0].List != tasksyntax.GeneralListName {
		t.Errorf("after the start: %+v, %v; want loose1 in %s", all, err, tasksyntax.GeneralListName)
	}
	if _, err := os.Stat(cn.TasksCheckedPath()); err != nil {
		t.Errorf("the start's mark: %v", err)
	}
}

// One that can't be read is said in the log, and no mark is written: the
// next start reads it again.
func TestOnSQLiteAStartLeavesNoMarkOverAnUnreadableTaskFile(t *testing.T) {
	cn, open := setupStoreWiki(t)
	storeByHandAt(t, cn, open, "{not json")
	log := stderrOf(t, func() { cn.SetUpTasks() })
	if !strings.Contains(log, "tasks.json") {
		t.Errorf("the log doesn't name the file: %q", log)
	}
	if _, err := os.Stat(cn.TasksCheckedPath()); !os.IsNotExist(err) {
		t.Errorf("the mark over a file that can't be read: %v, want none", err)
	}
}
