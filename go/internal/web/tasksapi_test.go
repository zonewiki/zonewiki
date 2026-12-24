package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store/storetest"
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

// Of two owners' tasks of one id a batch update changes the one alice reads
// by it, as one task's update does: what was made from the one read (its
// tags, say, put back by an undo) never goes to the other's.
func TestABatchUpdateChangesTheTaskReadByItsID(t *testing.T) {
	const id = "0a1b2c3d-0000-4000-8000-0000000000e1"
	alice := access.AsUser("alice")
	for name, more := range map[string]string{"open": "", "closed": `,"closed_at":"2099-01-01T00:00:00Z"`} {
		t.Run(name, func(t *testing.T) {
			wk := wikitest.New(t, nil)
			wikitest.WithUsers(t, wk, "alice")
			storetest.GitOn(t, wk.Store, "~/alice/home")
			for _, o := range []access.Owner{taskmodel.SharedOwner(), taskmodel.UserOwner("alice")} {
				path := wk.Access.TaskFiles.OpenPath(o)
				if more != "" {
					path = filepath.Join(filepath.Dir(path), "closed.json")
				}
				suiteByHand(t, wk, path, `[{"id":"`+id+`","title":"of `+o.String()+`"`+more+`}]`)
			}
			read := wk.Tasks.FindTasks(alice, id)[0]
			w := httptest.NewRecorder()
			r := withUser(httptest.NewRequest("POST", "/api/tasks/batch-update", strings.NewReader(`{"tasks":[{"id":"`+id+`","tags":["x"]}]}`)), "alice")
			if err := web(wk).apiBatchUpdate(w, r); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(w.Body.String(), `"`+read.Title+`"`) {
				t.Errorf("read the task %q, the batch changed %s", read.Title, w.Body)
			}
		})
	}
}

// Of two owners' tasks of one id a batch of one closes, or reopens, the
// first that can be, and the other stays, in its file: also where the one
// is a keep task, which stays open, and the other isn't.
func TestABatchCompleteKeepsTheOtherOwnersTask(t *testing.T) {
	const id, kept, shut = "0a1b2c3d-0000-4000-8000-0000000000e1", `,"keep":true`, `,"closed_at":"2099-01-01T00:00:00Z"`
	shared, own := taskmodel.SharedOwner(), taskmodel.UserOwner("alice")
	for name, c := range map[string]struct{ body, main, mine, wantMain, wantMine string }{
		"done":             {"", "", "", "closed", "open"},
		"won't do":         {`,"wont_do":true`, "", "", "closed", "open"},
		"done, first kept": {"", kept, "", "open", "open"},
		"done, other kept": {"", "", kept, "closed", "open"},
		"reopened":         {`,"completed":false`, shut, shut, "open", "closed"},
		"one to reopen":    {`,"completed":false`, "", shut, "open", "open"},
	} {
		t.Run(name, func(t *testing.T) {
			wk := wikitest.New(t, nil)
			wikitest.WithUsers(t, wk, "alice")
			storetest.GitOn(t, wk.Store, "~/alice/home")
			for o, more := range map[access.Owner]string{shared: c.main, own: c.mine} {
				path := wk.Access.TaskFiles.OpenPath(o)
				if more == shut {
					path = filepath.Join(filepath.Dir(path), "closed.json")
				}
				suiteByHand(t, wk, path, `[{"id":"`+id+`","title":"of `+o.String()+`"`+more+`}]`)
			}
			w := httptest.NewRecorder()
			r := withUser(httptest.NewRequest("POST", "/api/tasks/batch-complete", strings.NewReader(`{"ids":["`+id+`"]`+c.body+`}`)), "alice")
			if err := web(wk).apiBatchComplete(w, r); err != nil {
				t.Fatal(err)
			}
			for o, want := range map[access.Owner]string{shared: c.wantMain, own: c.wantMine} {
				open, closed, err := wk.Access.TaskFiles.OwnerTasksStrict(o)
				if err != nil {
					t.Fatal(err)
				}
				if len(open)+len(closed) != 1 || (len(open) == 1) != (want == "open") {
					t.Errorf("%s's: %d open, %d closed, want it %s", o, len(open), len(closed), want)
				}
			}
		})
	}
}
