package web

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/wiki/wikitest"
)

// Completed again by the batch, a repeating task whose next occurrence is
// done makes no other: one done before, or in the same batch before it.
func TestBatchCompleteMakesNoSecondNextOccurrence(t *testing.T) {
	alice := access.AsUser("alice")
	for _, together := range []bool{true, false} {
		wk := wikitest.New(t, nil)
		wikitest.WithUsers(t, wk, "alice")
		write := func(id, body string) {
			t.Helper()
			data, _ := jsonobj.As[jsonobj.Obj](json.RawMessage(body))
			if _, err := wk.Tasks.UpdateTask(alice, id, data, ""); err != nil {
				t.Fatal(err)
			}
		}
		data, _ := jsonobj.As[jsonobj.Obj](json.RawMessage(`{"title": "Water", "due_date": "2026-01-05", "rec_type": "daily"}`))
		task, err := wk.Tasks.CreateTask(alice, data, "Add")
		if err != nil {
			t.Fatal(err)
		}
		write(task.ID, `{"completed": true}`)
		next := wk.Access.TaskFiles.Open(alice)[0]
		write(next.ID, `{"title": "Changed"}`) // so reopening leaves it
		ids := []string{task.ID}
		if together {
			ids = append(ids, next.ID)
		} else {
			write(next.ID, `{"completed": true}`)
		}
		write(task.ID, `{"completed": false}`)
		body, _ := json.Marshal(map[string]any{"ids": ids})
		w := httptest.NewRecorder()
		if err := web(wk).apiBatchComplete(w, withUser(httptest.NewRequest("POST", "/api/tasks/batch-complete", strings.NewReader(string(body))), "alice")); err != nil {
			t.Fatal(err)
		}
		for _, o := range wk.Access.TaskFiles.Open(alice) {
			if o.SpawnedFrom == task.ID {
				t.Errorf("together %v: another next occurrence is made", together)
			}
		}
	}
}
