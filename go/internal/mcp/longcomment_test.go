package mcp

import (
	"encoding/json"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/wiki/wikitest"
)

// update_task with a comment that is too long writes nothing: not the title
// of the same call, nor the start of the comment.
func TestUpdateTaskRefusesALongCommentBeforeItWrites(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice")
	alice := access.AsUser("alice")
	task, err := wk.Tasks.CreateTask(alice, jsonobj.Obj{"title": json.RawMessage(`"Offer"`)}, "Create task")
	if err != nil {
		t.Fatal(err)
	}
	said, failed := spacedToolsCall(t, wk, "update_task", map[string]any{"id": task.ID, "title": "Order", "comment": strings.Repeat("y", 3007)}, alice)
	if want := "A comment has at most 2000 characters, this one has 3007"; !failed || said != want {
		t.Errorf("answered %q, want %q", said, want)
	}
	if now := wk.Tasks.TasksByID(alice, []string{task.ID})[task.ID]; now == nil || now.Title != "Offer" || len(now.Comments) != 0 {
		t.Errorf("the task is now %+v", now)
	}
}
