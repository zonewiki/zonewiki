package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/refusal"
	"zonewiki/internal/wiki/wikitest"
)

// The checks a task route makes of its request before it writes: each
// handler, called as tasksRoute calls it, refuses as invalid (a 400 with
// {"error": …}) in the words tasks.js shows, and the task stays as it was.
func TestTaskRouteRefusesItsRequest(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	task, err := wk.Tasks.CreateTask(access.AsUser("alice"), jsonobj.Obj{
		"title":       json.RawMessage(`"Pack"`),
		"description": json.RawMessage(`"- [x] tent"`),
		"tags":        json.RawMessage(`["trip"]`),
	}, "Create task")
	if err != nil {
		t.Fatal(err)
	}
	asked := func(method, target, body string) *http.Request {
		r := withUser(httptest.NewRequest(method, target, strings.NewReader(body)), "alice")
		r.SetPathValue("id", task.ID)
		return r
	}
	w := httptest.NewRecorder()
	for _, c := range []struct {
		err error
		msg string
	}{
		{web(wk).apiToggleCheck(w, asked("POST", "/api/tasks/"+task.ID+"/toggle-check", `{"idx": -1}`)), "idx must not be negative"},
		{web(wk).apiClosed(w, asked("GET", "/api/tasks/closed?limit=0", "")), "limit must be a number from 1"},
		{web(wk).apiClosed(w, asked("GET", "/api/tasks/closed?limit=x", "")), "limit must be a number from 1"},
		{web(wk).apiClosed(w, asked("GET", "/api/tasks/closed?year=26&limit=5", "")), "year must be YYYY"},
		{web(wk).apiBatchTag(w, asked("POST", "/api/tasks/batch-tag", `{"ids": ["`+task.ID+`"], "add": "x"}`)), "add/remove must be lists of strings"},
	} {
		if rf, ok := refusal.RefusalOf(c.err); !ok || rf.Kind != refusal.RefusedInvalid || rf.Text() != c.msg {
			t.Errorf("%v, want refused as invalid: %q", c.err, c.msg)
		}
	}
	if w.Body.Len() != 0 {
		t.Errorf("answered %q", w.Body)
	}
	now := wikitest.OpenByID(wk, "alice")[task.ID]
	if now == nil || now.Description != "- [x] tent" || !slices.Equal(now.Tags, []string{"trip"}) {
		t.Errorf("the task changed: %+v", now)
	}
}
