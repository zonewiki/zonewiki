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

// unnamedLists: brokenPastWeb with four lists of bob's: herbs and layoffs
// (set to Hide when sharing) in the main space, his own diary, dev's plum.
func unnamedLists(t *testing.T) (*wiki.Wiki, func(user, target string) string) {
	t.Helper()
	wk, do := brokenPastWeb(t)
	bob := access.AsUser("bob")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		for name, group := range map[string]string{"herbs": "", "layoffs": "", "diary": "", "plum": "dev"} {
			if _, err := wk.Tasks.CreateListOp(ph, bob, name, name == "diary", false, group, ""); err != nil {
				t.Fatal(name, err)
			}
		}
	})
	for ref, set := range map[string]map[string]string{"layoffs": {"noshare": "1"}, "private/diary": {"home": "off"}} {
		if err := wk.Tasks.SetListSettingsOp(bob, ref, set); err != nil {
			t.Fatal(ref, err)
		}
	}
	return wk, func(user, target string) string {
		w := do(user, "GET", target, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%q, %s: %d", user, target, w.Code)
		}
		return w.Body.String()
	}
}

// A task given to someone outside its space (a drop By person) is refused
// without the space's title in sharing mode, or its list's name.
func TestARefusedAssigneeNamesNoSpaceInSharingMode(t *testing.T) {
	wk, _ := unnamedLists(t)
	var task *access.Task
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		task = wikitest.NewTask(ph, t, wk, "bob", "Write letter", false, "list", "dev/plum")
	})
	mux := http.NewServeMux()
	web(wk).tasksRoutes(mux)
	for _, sharing := range []bool{true, false} {
		r, w := httptest.NewRequest("POST", "/api/tasks/batch-update", strings.NewReader(`{"tasks": [{"id": "`+task.ID+`", "assignee": "alice"}]}`)), httptest.NewRecorder()
		want := "alice isn't in the space dev: a task of its list #plum is given to one of its members"
		if sharing {
			r.AddCookie(&http.Cookie{Name: sharingCookie, Value: "1"})
			want = "alice isn't in the space (hidden): a task of its list (hidden) is given to one of its members"
		}
		mux.ServeHTTP(w, withUser(r, "bob"))
		var got struct{ Error string }
		if json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Error != want {
			t.Errorf("sharing %v: %d %s, want %q", sharing, w.Code, w.Body, want)
		}
	}
}

// In sharing mode the browser is told of each list of a private or made
// space, and of one set to Hide when sharing, that it isn't named unasked:
// the rule the list switcher goes by. Asked without a request all are named.
func TestTheBrowserIsToldWhichListsAreNotNamedUnasked(t *testing.T) {
	wk, _ := unnamedLists(t)
	sv, bob := web(wk), access.AsUser("bob")
	lists := wk.Tasks.TaskLists(bob)
	for ref, unnamed := range map[string]bool{"herbs": false, "layoffs": true, "private/diary": true, "dev/plum": true} {
		l, ok := lists[ref]
		if !ok {
			t.Fatalf("no list %s", ref)
		}
		for _, sharing := range []bool{false, true} {
			rq := &shared.Req{User: bob, Sharing: sharing}
			c := sv.listChoiceOf(rq, l, "")
			if c.Unnamed != (sharing && unnamed) || c.Unnamed == namesUnasked(rq, l) || c.Hidden != (sharing && ref == "layoffs") {
				t.Errorf("%s, sharing %v: unnamed %v, hidden %v", ref, sharing, c.Unnamed, c.Hidden)
			}
		}
		if sv.listChoiceOf(nil, l, "").Unnamed {
			t.Errorf("%s, without a request: unnamed", ref)
		}
	}
}

// My tasks links to the lists left out of it, but in sharing mode, where the
// line reads as with none left out.
func TestMyTasksNamesNoListLeftOutWhileSharing(t *testing.T) {
	_, get := unnamedLists(t)
	line := func(who string) string {
		t.Helper()
		_, after, ok := strings.Cut(get(who, "/tasks?list=mine"), `tasks-mine-line">Your own tasks and what is assigned to you`)
		if !ok {
			t.Fatalf("%q: no line", who)
		}
		said, _, _ := strings.Cut(after, "</p>")
		return said
	}
	if got := line("bob"); !strings.Contains(got, `href="/tasks?list=private/diary"`) {
		t.Errorf("the list left out isn't linked: %s", got)
	}
	if got := strings.TrimSpace(line("bob, sharing")); got != "." {
		t.Errorf("sharing: the line goes on with %q", got)
	}
}

// Beside a page's tasks (a [[task:]] chip, Linked tasks, a section's) a list
// of a private or made space is named in sharing mode neither in words nor in
// a link; the main space's is.
func TestAPageNamesNoSpacesListBesideItsTaskWhileSharing(t *testing.T) {
	wk, _ := unnamedLists(t)
	sv, bob := web(wk), access.AsUser("bob")
	for ref, named := range map[string]bool{"herbs": true, "layoffs": false, "private/diary": false, "dev/plum": false} {
		var task *access.Task
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
			task = wikitest.NewTask(ph, t, wk, "bob", "Write letter", false, "list", ref)
		})
		links := []wiki.TaskLink{{ID: task.ID, Title: task.Title, List: task.List, Owner: task.Owner, Anchor: "plan"}}
		for _, sharing := range []bool{false, true} {
			rq := &shared.Req{User: bob, Sharing: sharing}
			for view, got := range map[string]string{
				"chip":         sv.renderNotes(rq, []noteText{{"See [[task:" + task.ID + "]]", place.FromNowhere()}}, false)[0],
				"linked tasks": sv.linkSections(rq, nil, links)[0].Links[0].Href,
				"section":      sv.sectionTaskChips(rq, links)["plan"],
			} {
				name := ref[strings.LastIndex(ref, "/")+1:]
				if !strings.Contains(got, "task="+task.ID) || strings.Contains(got, name) != (named || !sharing) {
					t.Errorf("%s of a task in %s, sharing %v: %s", view, ref, sharing, got)
				}
			}
		}
	}
}
