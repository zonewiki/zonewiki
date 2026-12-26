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
	t.Parallel()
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

// A batch that completes the next occurrence before the task it follows (its
// file says it is the older one) counts the one it made for that: the series
// goes on. Where that one doesn't repeat it has stopped, and the task makes
// a next one.
func TestABatchCountsTheNextOccurrenceItMadeItself(t *testing.T) {
	t.Parallel()
	const first, second = "0a1b2c3d-0000-4000-8000-0000000000e5", "0a1b2c3d-0000-4000-8000-0000000000f1"
	const daily = `, "recurrence": {"type": "daily", "interval": 1}`
	for _, c := range []struct{ repeats, follows string }{{daily, second}, {"", first}} {
		wk := wikitest.New(t, nil)
		wikitest.WithUsers(t, wk, "alice")
		text := `[{"id": "` + second + `", "title": "Water", "due_date": "2026-01-06", "created_at": "2026-01-01T00:00:00", "spawned_from": "` + first + `"` + c.repeats + `},
			{"id": "` + first + `", "title": "Water", "due_date": "2026-01-05", "created_at": "2026-01-02T00:00:00"` + daily + `}]`
		wikitest.ByHand(t, wk, "main/_tasks/tasks.json", &text)
		w := httptest.NewRecorder()
		body := `{"ids": ["` + first + `", "` + second + `"]}`
		if err := web(wk).apiBatchComplete(w, withUser(httptest.NewRequest("POST", "/api/tasks/batch-complete", strings.NewReader(body)), "alice")); err != nil {
			t.Fatal(err)
		}
		open := wk.Access.TaskFiles.Open(access.AsUser("alice"))
		if len(open) != 1 || open[0].SpawnedFrom != c.follows {
			t.Errorf("the next one repeats %v: open are %+v, want one that follows %s", c.repeats != "", open, c.follows)
		}
	}
}
