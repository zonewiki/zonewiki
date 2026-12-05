package wiki

import (
	"os"
	"testing"
	"zonewiki/internal/taskmodel"
)

// Closing a task whose closed file can't be written keeps it: the file
// that gains the task (its list's closed.json) is written before the one
// that loses it (its open file), inside one space as between two.
func TestClosingATaskWhoseClosedFileFailsKeepsIt(t *testing.T) {
	wk := taskMoveWiki(t)
	task := newTestTask(t, wk, "alice", "Sow", false, "list", "board")
	if err := os.MkdirAll(wk.TaskFiles.PathIn(taskmodel.SharedOwner, "board", "closed.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	data := JSONObj{}
	data.Set("completed", true)
	if _, err := wk.UpdateTask(AsUser("alice"), task.ID, data, ""); err == nil {
		t.Fatal("closed")
	}
	if inNoFile(wk, task.ID) {
		t.Error("the task is in no file")
	}
}
