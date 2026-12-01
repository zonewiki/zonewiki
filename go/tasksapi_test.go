package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// The checks a task route makes of its request before it writes: each
// handler, called as tasksRoute calls it, refuses as invalid (a 400 with
// {"error": …}) in the words tasks.js shows, and the task stays as it was.
func TestTaskRouteRefusesItsRequest(t *testing.T) {
	wk := testWiki(t, nil)
	withUsers(t, wk, "alice")
	task, err := wk.createTask(asUser("alice"), jsonObj{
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
		{wk.apiToggleCheck(w, asked("POST", "/api/tasks/"+task.ID+"/toggle-check", `{"idx": -1}`)), "idx must not be negative"},
		{wk.apiClosed(w, asked("GET", "/api/tasks/closed?limit=0", "")), "limit must be a number from 1"},
		{wk.apiClosed(w, asked("GET", "/api/tasks/closed?limit=x", "")), "limit must be a number from 1"},
		{wk.apiClosed(w, asked("GET", "/api/tasks/closed?year=26&limit=5", "")), "year must be YYYY"},
		{wk.apiBatchTag(w, asked("POST", "/api/tasks/batch-tag", `{"ids": ["`+task.ID+`"], "add": "x"}`)), "add/remove must be lists of strings"},
	} {
		if rf, ok := refusalOf(c.err); !ok || rf.kind != refusedInvalid || rf.msg != c.msg {
			t.Errorf("%v, want refused as invalid: %q", c.err, c.msg)
		}
	}
	if w.Body.Len() != 0 {
		t.Errorf("answered %q", w.Body)
	}
	now := openByID(wk, "alice")[task.ID]
	if now == nil || now.Description != "- [x] tent" || !slices.Equal(now.Tags, []string{"trip"}) {
		t.Errorf("the task changed: %+v", now)
	}
}
