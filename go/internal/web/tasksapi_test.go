package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The checks a task route makes of its request before it writes: each
// handler, called as tasksRoute calls it, refuses as invalid (a 400 with
// {"error": …}) in the words tasks.js shows, and the task stays as it was.
func TestTaskRouteRefusesItsRequest(t *testing.T) {
	t.Parallel()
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
		{web(wk).apiToggleCheck(w, asked("POST", "/api/tasks/"+task.ID+"/toggle-check", `{"idx": 0, "on": true}`)), "key must be a string"},
		{web(wk).apiToggleCheck(w, asked("POST", "/api/tasks/"+task.ID+"/toggle-check", `{"key": "x", "on": "x"}`)), "on must be true or false"},
		{web(wk).apiToggleCheck(w, asked("POST", "/api/tasks/"+task.ID+"/toggle-check", `{"key": "x"}`)), "on must be true or false"},
		{web(wk).apiClosed(w, asked("GET", "/api/tasks/closed?limit=0", "")), "limit must be a number from 1"},
		{web(wk).apiClosed(w, asked("GET", "/api/tasks/closed?limit=x", "")), "limit must be a number from 1"},
		{web(wk).apiClosed(w, asked("GET", "/api/tasks/closed?year=26&limit=5", "")), "year must be YYYY"},
		{web(wk).apiBatchTag(w, asked("POST", "/api/tasks/batch-tag", `{"ids": ["`+task.ID+`"], "add": "x"}`)), "add/remove must be lists of strings"},
		{web(wk).apiBatchTag(w, asked("POST", "/api/tasks/batch-tag", `{"ids": ["`+task.ID+`"], "add": 7}`)), "add/remove must be lists of strings"},
		{web(wk).apiBatchTag(w, asked("POST", "/api/tasks/batch-tag", `{"ids": ["`+task.ID+`"], "add": [1]}`)), "add must be a list of strings"},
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
	t.Parallel()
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
	t.Parallel()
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

// A batch update that moves an archived task to a space with another of its
// id in the same month's archive is refused, both kept.
func TestABatchMoveOntoAnArchivedTaskOfTheSameIDIsRefused(t *testing.T) {
	t.Parallel()
	wk := gardenWiki(t)
	storetest.GitOn(t, wk.Store, "garden")
	batchMoveSameID(t, wk)
}

func TestOnSQLiteABatchMoveOntoAnArchivedTaskOfTheSameIDIsRefused(t *testing.T) {
	wk := pageReadsOnSQLite(t, nil)
	wikitest.FileSettings(t, wk)
	if _, err := wk.Spaces.MakeSpaceOnHost("garden", []wiki.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}}, false); err != nil {
		t.Fatal(err)
	}
	batchMoveSameID(t, wk)
}

func batchMoveSameID(t *testing.T, wk *wiki.Wiki) {
	const id = "0a1b2c3d-0000-4000-8000-0000000000e1"
	lists := map[access.Owner]string{taskmodel.SharedOwner(): "board", taskmodel.SpaceOwner("garden"): "beds"}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		wikitest.MustList(ph, t, wk, "alice", "board", false)
		if _, err := wk.Tasks.CreateListOp(ph, access.AsUser("alice"), "beds", false, false, "garden", ""); err != nil {
			t.Fatal(err)
		}
	})
	for o, list := range lists {
		suiteByHand(t, wk, wk.Access.TaskFiles.PathIn(o, list, "closed-2020-01.json"), `[{"id":"`+id+`","title":"of `+list+`","list":"`+list+`","closed_at":"2020-01-05T10:00:00"}]`)
	}
	send := func(confirm string) (*httptest.ResponseRecorder, error) {
		w := httptest.NewRecorder()
		body := `{"tasks":[{"id":"` + id + `","list":"garden/beds","confirm":"` + confirm + `"}]}`
		return w, web(wk).apiBatchUpdate(w, withUser(httptest.NewRequest("POST", "/api/tasks/batch-update", strings.NewReader(body)), "alice"))
	}
	w, err := send("")
	if err == nil && w.Code == http.StatusConflict { // asked first
		var asked struct{ Confirm string }
		if err := json.Unmarshal(w.Body.Bytes(), &asked); err != nil {
			t.Fatal(err)
		}
		w, err = send(asked.Confirm)
	}
	if !errors.Is(err, taskfiles.ErrIDTaken) {
		t.Errorf("answered %v: %s", err, w.Body)
	}
	for o, list := range lists {
		_, closed, err := wk.Access.TaskFiles.OwnerTasksStrict(o)
		if err != nil || len(closed) != 1 || closed[0].Title != "of "+list {
			t.Errorf("%s's: %+v, %v", o, closed, err)
		}
	}
}

// A batch's add_tags and remove_tags change each task's tags as the write
// finds them, as one task's update does: the undo of a bulk tag.
func TestBatchUpdateChangesTheTagsEachTaskHas(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	alice := access.AsUser("alice")
	ids := map[string]string{}
	for title, tags := range map[string]string{"One": `["theirs", "batch"]`, "Two": `["batch"]`, "Three": `["work", "b"]`} {
		data, _ := jsonobj.As[jsonobj.Obj](json.RawMessage(`{"title": "` + title + `", "tags": ` + tags + `}`))
		task, err := wk.Tasks.CreateTask(alice, data, "Add")
		if err != nil {
			t.Fatal(err)
		}
		ids[title] = task.ID
	}
	body := `{"tasks": [{"id": "` + ids["One"] + `", "add_tags": ["old"], "remove_tags": ["BATCH"]}, {"id": "` + ids["Two"] + `", "remove_tags": ["batch"]}, {"id": "` + ids["Three"] + `", "add_tags": ["Work"], "remove_tags": ["work"]}]}`
	w := httptest.NewRecorder()
	if err := web(wk).apiBatchUpdate(w, withUser(httptest.NewRequest("POST", "/api/tasks/batch-update", strings.NewReader(body)), "alice")); err != nil {
		t.Fatal(err)
	}
	for title, want := range map[string]string{"One": "theirs old", "Two": "", "Three": "Work b"} {
		task := wk.Access.TaskFiles.Find(ids[title])
		if got := strings.Join(task.Tags, " "); got != want {
			t.Errorf("%s has %q, not %q", title, got, want)
		}
	}
}
