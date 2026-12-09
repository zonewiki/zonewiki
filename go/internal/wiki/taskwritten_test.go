package wiki

import (
	"encoding/json"
	"reflect"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/content"
	"zonewiki/internal/people"
)

// taskWrittenWiki: a wiki of alice, bob and carol, with alice's shared
// list team, whose hook Hooks.TaskWritten
// records what each task write tells it, in place of news's handler.
func taskWrittenWiki(t *testing.T) (*Wiki, *[]content.TaskWrite) {
	t.Helper()
	config := ""
	for _, name := range []string{"alice", "bob", "carol"} {
		config += "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n"
	}
	wk, _ := configWiki(t, config)
	if _, err := wk.CreateListOp(access.AsUser("alice"), "team", false, false, "", ""); err != nil {
		t.Fatal(err)
	}
	var got []content.TaskWrite
	wk.Hooks.TaskWritten = func(w content.TaskWrite) { got = append(got, w) }
	return wk, &got
}

// What a task write hands the hook (Hooks.TaskWritten): who wrote, the task
// as written, who had it before (nil for a new task), who its text names,
// and a comment's text as the file holds it, not as it was sent.
func TestATaskWriteTellsTheHookWhatItWrote(t *testing.T) {
	t.Parallel()
	wk, got := taskWrittenWiki(t)
	alice := access.AsUser("alice")
	data := JSONObj{}
	for k, v := range map[string]string{"title": "Offer", "list": "team", "assignee": "bob", "description": "Ask @carol"} {
		data[k], _ = json.Marshal(v)
	}
	task, err := wk.CreateTask(alice, data, "Create task")
	if err != nil {
		t.Fatal(err)
	}
	want := []content.TaskWrite{{By: "alice", Task: task, Named: []string{"carol"}}}
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("after the create, the hook got %+v, want %+v", *got, want)
	}
	updated, err := wk.UpdateTask(alice, task.ID, JSONObj{"assignee": json.RawMessage(`"carol"`)}, "")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, content.TaskWrite{By: "alice", Task: updated, Before: AssignedBefore{task.ID: "bob"}})
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("after the update, the hook got %+v, want %+v", *got, want)
	}
	commented, err := wk.AddComment(access.AsUser("carol"), task.ID, "  Done, @bob\r\nsee the file  \r\n", "Comment")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, content.TaskWrite{By: "carol", Task: commented, Named: []string{"bob"}, Comment: "Done, @bob\nsee the file", Commented: true})
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("after the comment, the hook got %+v, want %+v", *got, want)
	}
}

// A wiki's hook is news's handler (taskWritten) from NewWiki on: a hook
// that tells no one would pass every test above, since they replace it.
// It compares the methods, not their receivers: Go shares one wrapper per
// method, so a hook bound to another Wiki would pass too.
func TestAWikisTaskHookIsNewsHandler(t *testing.T) {
	t.Parallel()
	wk, _ := configWiki(t, "")
	if wk.Hooks.TaskWritten == nil || reflect.ValueOf(wk.Hooks.TaskWritten).Pointer() != reflect.ValueOf(wk.taskWritten).Pointer() {
		t.Fatal("NewWiki's TaskWritten is not news's handler, taskWritten: a task write would tell no one")
	}
}
