package content

import (
	"testing"
	"zonewiki/internal/tasks"

	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/taskmodel"
)

// A nameless asker gives a task to no one, not even to a name its history
// says had it (HadAssignee), which a wiki without users can't check.
func TestANamelessAskerAssignsNoOne(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	if cn.Settings().Users != nil {
		t.Fatal("the test wants a wiki without users")
	}
	task := &access.Task{ID: "t1", Title: "Sow", Owner: taskmodel.SharedOwner, List: "garden",
		History: []tasks.HistoryEntry{{At: "2026-01-01T10:00", Event: "assigned", To: "bob"}}}
	data := jsonobj.Obj{}
	data.Set("assignee", "bob")
	if err := cn.ApplyAssignee(access.Asker{}, task, data); err == nil || task.Assignee != "" {
		t.Errorf("a nameless asker gave the task to %q (error %v)", task.Assignee, err)
	}
}
