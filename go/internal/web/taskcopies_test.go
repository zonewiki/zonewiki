package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki"
)

const taskCopyID = "0a1b2c3d-0000-4000-8000-0000000000f1"

// taskCopies: a wiki with alice's task of the id in garden, and one of her
// own, in ~/alice/home; both open, with a comment and a box to tick.
func taskCopies(t *testing.T) *wiki.Wiki {
	t.Helper()
	wk := gardenWiki(t)
	storetest.GitOn(t, wk.Store, "garden")
	for _, o := range taskCopyOwners {
		suiteByHand(t, wk, wk.Access.TaskFiles.OpenPath(o), `[{"id":"`+taskCopyID+`","title":"T","created_by":"alice","created_at":"2026-01-01T00:00:00Z",
			"comments":[{"id":"c1","at":"2026-01-01T10:00","by":"alice","text":"Hi"}]}]`)
	}
	return wk
}

var taskCopyOwners = map[string]access.Owner{"garden": taskmodel.SpaceOwner("garden"), "~/alice/home": taskmodel.UserOwner("alice")}

func taskCopyAsk(wk *wiki.Wiki, method, target, body string) *httptest.ResponseRecorder {
	mux, w := http.NewServeMux(), httptest.NewRecorder()
	web(wk).tasksRoutes(mux)
	mux.ServeHTTP(w, withUser(httptest.NewRequest(method, target, strings.NewReader(body)), "alice"))
	return w
}

// taskCopyText: the tasks of the space, open and closed, as its files hold them.
func taskCopyText(t *testing.T, wk *wiki.Wiki, space string) string {
	t.Helper()
	open, closed, err := wk.Access.TaskFiles.OwnerTasksStrict(taskCopyOwners[space])
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, x := range append(open, closed...) {
		b, err := x.JSON(true)
		if err != nil {
			t.Fatal(err)
		}
		out.Write(b)
	}
	return out.String()
}

// Every route that takes a task's id takes a copy's name, its space's slashes
// in the path escaped, writes that copy alone and answers it by that name; the
// name of a space there is none of is answered as an id no task has, and
// writes nothing.
func TestEachTaskRouteTakesTheCopyNamed(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ method, path, body string }{
		"change":         {"PUT", "/ID", `{"title":"New"}`},
		"complete":       {"PUT", "/ID", `{"completed":true}`},
		"comment":        {"POST", "/ID/comments", `{"text":"More"}`},
		"edit comment":   {"PUT", "/ID/comments/c1", `{"text":"More"}`},
		"delete comment": {"DELETE", "/ID/comments/c1", ""},
		"delete":         {"DELETE", "/ID", ""},
		"batch delete":   {"POST", "/batch-delete", `{"ids":["ID"]}`},
		"batch complete": {"POST", "/batch-complete", `{"ids":["ID"]}`},
		"batch tag":      {"POST", "/batch-tag", `{"ids":["ID"],"add":["new"]}`},
		"batch update":   {"POST", "/batch-update", `{"tasks":[{"id":"ID","title":"New"}]}`},
		"reorder":        {"POST", "/reorder", `{"moves":[{"id":"ID"}]}`},
	} {
		for space, other := range map[string]string{"garden": "~/alice/home", "~/alice/home": "garden"} {
			t.Run(name+" in "+space, func(t *testing.T) {
				t.Parallel()
				wk := taskCopies(t)
				ask := func(id string) *httptest.ResponseRecorder {
					return taskCopyAsk(wk, c.method, "/api/tasks"+strings.ReplaceAll(c.path, "ID", url.PathEscape(id)), strings.ReplaceAll(c.body, "ID", id))
				}
				named, kept := taskCopyText(t, wk, space), taskCopyText(t, wk, other)
				none, nowhere := ask("0a1b2c3d-0000-4000-8000-0000000000ff"), ask(taskCopyID+"@nowhere")
				if none.Code != nowhere.Code || none.Body.String() != nowhere.Body.String() {
					t.Errorf("a space there is none of: %d %s, no task: %d %s", nowhere.Code, nowhere.Body, none.Code, none.Body)
				}
				if taskCopyText(t, wk, space) != named || taskCopyText(t, wk, other) != kept {
					t.Error("one of those wrote")
				}
				w := ask(taskCopyID + "@" + space)
				if w.Code >= http.StatusBadRequest {
					t.Fatalf("%d %s", w.Code, w.Body)
				}
				if w.Body.Len() > 0 && !strings.Contains(w.Body.String(), `"id":"`+taskCopyID+"@"+space+`"`) {
					t.Errorf("answered %s", w.Body)
				}
				if taskCopyText(t, wk, space) == named {
					t.Error("the copy named is as it was")
				}
				if got := taskCopyText(t, wk, other); got != kept {
					t.Errorf("the other copy is %s, was %s", got, kept)
				}
			})
		}
	}
}

// The lists give both copies by their names, also when one is closed, and the
// reads by a name give that copy.
func TestTheTaskListsNameTheCopies(t *testing.T) {
	t.Parallel()
	wk := taskCopies(t)
	ids := func(target string) string {
		t.Helper()
		w := taskCopyAsk(wk, "GET", target, "")
		var got struct {
			Tasks []struct{ ID string }
			Order []string
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatalf("%s: %d %s", target, w.Code, w.Body)
		}
		said := map[string]bool{}
		for _, x := range got.Tasks {
			said[x.ID] = true
		}
		out := ""
		for _, space := range []string{"garden", "~/alice/home"} {
			if said[taskCopyID+"@"+space] {
				out += space + " "
			}
		}
		if len(said) != strings.Count(out, " ") {
			t.Errorf("%s: %s", target, w.Body)
		}
		return out
	}
	if got := ids("/api/tasks?with=order"); got != "garden ~/alice/home " {
		t.Errorf("open: %q", got)
	}
	if w := taskCopyAsk(wk, "PUT", "/api/tasks/"+url.PathEscape(taskCopyID+"@~/alice/home"), `{"completed":true}`); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if got := ids("/api/tasks?with=order"); got != "garden " {
		t.Errorf("open, one closed: %q", got)
	}
	if got := ids("/api/tasks/closed?limit=1&task=" + url.QueryEscape(taskCopyID+"@~/alice/home")); got != "~/alice/home " {
		t.Errorf("closed: %q", got)
	}
	if w := taskCopyAsk(wk, "GET", "/api/tasks/"+url.PathEscape(taskCopyID+"@~/alice/home")+"/card", ""); w.Code != http.StatusOK {
		t.Errorf("the card: %d %s", w.Code, w.Body)
	}
	if w := taskCopyAsk(wk, "GET", "/api/tasks/"+taskCopyID+"@nowhere/card", ""); w.Code != http.StatusNotFound {
		t.Errorf("no card: %d %s", w.Code, w.Body)
	}
}
