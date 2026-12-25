package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// hiddenListTask: a wiki with a task "Write letter" of alice's in the list
// team, which is set to Hide when sharing.
func hiddenListTask(t *testing.T) (*Server, *access.Task) {
	wk, sv := listTabsViewSetup(t)
	listTabsViewSet(t, wk, taskmodel.SharedOwner(), "team", "", map[string]string{"noshare": "1"})
	var task *access.Task
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		task = wikitest.NewTask(ph, t, wk, "alice", "Write letter", false, "list", "team")
	})
	return sv, task
}

// Each view of a page or a search that names a task's list, for alice with
// sharing off and on, by turns: what one is given never comes from the other.
func TestAHiddenListIsNotNamedBesideItsTask(t *testing.T) {
	sv, task := hiddenListTask(t)
	views := map[string]func(rq *shared.Req) string{
		"a task's chip in notes": func(rq *shared.Req) string {
			return sv.renderNotes(rq, []noteText{{"See [[task:" + task.ID + "]]", place.FromNowhere()}}, false)[0]
		},
		"a page's linked tasks": func(rq *shared.Req) string {
			links := []wiki.TaskLink{{ID: task.ID, Title: task.Title, List: task.List, Owner: task.Owner, Anchor: "plan"}}
			return sv.linkSections(rq, nil, links)[0].Links[0].Href + " " + sv.sectionTaskChips(rq, links)["plan"]
		},
		"a search's result": func(rq *shared.Req) string {
			raw, err := json.Marshal(sv.doSearch(rq, "letter", false, 5, false))
			if err != nil {
				t.Fatal(err)
			}
			return string(raw)
		},
		"a search for its name": func(rq *shared.Req) string {
			raw, err := json.Marshal(sv.doSearch(rq, "team", false, 5, false))
			if err != nil {
				t.Fatal(err)
			}
			return string(raw)
		},
	}
	for name, view := range views {
		for _, sharing := range []bool{false, true, false, true} {
			got := view(&shared.Req{User: access.AsUser("alice"), Sharing: sharing})
			if !strings.Contains(got, "task="+task.ID) {
				t.Errorf("%s, sharing %v: no link to the task: %s", name, sharing, got)
			}
			if strings.Contains(got, "team") == sharing {
				t.Errorf("%s, sharing %v: %s", name, sharing, got)
			}
		}
	}
}

// A refusal of the tasks' API says no list's name in sharing mode: the one
// chosen was called "(hidden)", or isn't there to say whether it hides.
func TestARefusalNamesNoListInSharingMode(t *testing.T) {
	sv, _ := hiddenListTask(t)
	_, err := sv.wk.Tasks.CreateTask(access.AsUser("alice"), jsonobj.Obj{"title": json.RawMessage(`"x"`), "list": json.RawMessage(`"layoffs"`)}, "")
	for _, sharing := range []bool{true, false} { // one refusal said to both
		r, w := httptest.NewRequest("POST", "/api/tasks", nil), httptest.NewRecorder()
		want := "No list #layoffs"
		if sharing {
			r.AddCookie(&http.Cookie{Name: sharingCookie, Value: "1"})
			want = "No list (hidden)"
		}
		tasksRoute(func(http.ResponseWriter, *http.Request) error { return err })(w, r)
		var got struct{ Error string }
		if json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Error != want {
			t.Errorf("sharing %v: %d %s, want %q", sharing, w.Code, w.Body, want)
		}
	}
}

// The settings route's refusal names no list in sharing mode either.
func TestTheSettingsRouteNamesNoListInSharingMode(t *testing.T) {
	sv, _ := hiddenListTask(t)
	mux := http.NewServeMux()
	sv.tasksRoutes(mux)
	for _, sharing := range []bool{true, false} {
		r, w := httptest.NewRequest("POST", "/api/tasks/settings", strings.NewReader(`{"list": "nosuch", "set": {"keep": "1"}}`)), httptest.NewRecorder()
		if sharing {
			r.AddCookie(&http.Cookie{Name: sharingCookie, Value: "1"})
		}
		mux.ServeHTTP(w, withUser(r, "alice"))
		if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "nosuch") == sharing {
			t.Errorf("sharing %v: %d %s", sharing, w.Code, w.Body)
		}
	}
}
