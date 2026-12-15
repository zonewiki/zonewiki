package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskmodel"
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

// An import is worked out before anything is written: which of the file's
// tasks it adds and where each goes, which it skips. Into a shared list a
// task goes there with the import's tags; one exported private stays
// private, in the importer's Inbox; one whose id is here already is
// skipped.
func TestAnImportsPlanWritesNothing(t *testing.T) {
	wk := wikitest.ImportOpWiki(t)
	wikitest.MustList(t, wk, "alice", "shop", false)
	milk := wikitest.NewTask(t, wk, "alice", "Milk", false, "list", "shop")
	alice := access.AsUser("alice")
	data, ok := jsonobj.Parse([]byte(`{"list": "shop", "also": "moved", "file": {"zone_tasks": 1, "tasks": [
		{"id": "` + milk.ID + `", "title": "Milk"},
		{"title": "Bread", "tags": ["food"]},
		{"title": "Diary", "private": true}]}}`))
	if !ok {
		t.Fatal("the request isn't JSON")
	}
	snaps, add, err := importAsked(data)
	if err != nil || len(snaps) != 3 || !slices.Contains(add, "moved") {
		t.Fatalf("asked: %d tasks, tags %v, %v", len(snaps), add, err)
	}
	shared, own := wk.Access.TaskFiles.OpenPath(""), wk.Access.TaskFiles.OpenPath("alice")
	before, ownBefore, sha := wikitest.FileText(t, shared), "", wikitest.HeadSHA(t, wk)
	if _, err := os.Stat(own); err == nil {
		ownBefore = wikitest.FileText(t, own)
	}

	wk.Access.TaskFiles.Lock()
	defer wk.Access.TaskFiles.Unlock()
	if _, err := web(wk).importTargetOf(alice, "garden"); err == nil || err.Error() != "No list #garden" {
		t.Errorf("into a list that isn't there: %v", err)
	}
	to, err := web(wk).importTargetOf(alice, "shop")
	if err != nil || to.list == nil || to.list.Name != "shop" || to.inbox {
		t.Fatalf("into shop: %+v, %v", to, err)
	}
	plan, err := web(wk).planImport(alice, snaps, add, to)
	if err != nil {
		t.Fatal(err)
	}
	if plan.skipped != 1 || len(plan.ids) != 2 || len(plan.generals) != 0 || plan.unassigned != 0 {
		t.Fatalf("plan: %+v", plan)
	}
	byTitle := map[string]*access.Task{}
	for _, task := range plan.active {
		if slices.Contains(plan.ids, task.ID) {
			byTitle[task.Title] = task
		}
	}
	if b := byTitle["Bread"]; b == nil || b.List != "shop" || b.Private() || !slices.Contains(b.Tags, "food") || !slices.Contains(b.Tags, "moved") {
		t.Errorf("bread: %+v", b)
	}
	if d := byTitle["Diary"]; d == nil || d.List != "" || !d.Private() || d.Owner != taskmodel.UserOwner("alice") {
		t.Errorf("the private task: %+v", d)
	}
	// Nothing is written yet.
	ownAfter := ""
	if _, err := os.Stat(own); err == nil {
		ownAfter = wikitest.FileText(t, own)
	}
	if wikitest.FileText(t, shared) != before || ownAfter != ownBefore || wikitest.HeadSHA(t, wk) != sha {
		t.Error("planning the import wrote something")
	}
}
