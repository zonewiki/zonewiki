package content

import (
	"encoding/json"
	"reflect"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/tasks"
)

// What a task write hands the hook (Hooks.TaskWritten): who wrote, the task
// as written, who had it before (nil for a new task), who its text names,
// and a comment's text as the file holds it, not as it was sent.
func TestATaskWriteTellsTheHookWhatItWrote(t *testing.T) {
	t.Parallel()
	cn, got := taskWrittenContent(t)
	alice := access.AsUser("alice")
	data := jsonobj.Obj{}
	for k, v := range map[string]string{"title": "Offer", "list": "team", "assignee": "bob", "description": "Ask @carol"} {
		data[k], _ = json.Marshal(v)
	}
	task, err := cn.CreateTask(alice, data, "Create task")
	if err != nil {
		t.Fatal(err)
	}
	want := []tasks.TaskWrite{{By: "alice", Task: task, Named: []string{"carol"}}}
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("after the create, the hook got %+v, want %+v", *got, want)
	}
	updated, err := cn.UpdateTask(alice, task.ID, jsonobj.Obj{"assignee": json.RawMessage(`"carol"`)}, "")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, tasks.TaskWrite{By: "alice", Task: updated, Before: tasks.AssignedBefore{task.ID: "bob"}})
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("after the update, the hook got %+v, want %+v", *got, want)
	}
	commented, err := cn.AddComment(access.AsUser("carol"), task.ID, "  Done, @bob\r\nsee the file  \r\n", "Comment")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, tasks.TaskWrite{By: "carol", Task: commented, Named: []string{"bob"}, Comment: "Done, @bob\nsee the file", Commented: true})
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("after the comment, the hook got %+v, want %+v", *got, want)
	}
}
