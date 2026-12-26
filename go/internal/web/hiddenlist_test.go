package web

import (
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

// A refusal of the tasks' API names no space in sharing mode, whatever the
// change was refused for; one picked or typed in the New list dialog stays
// where the user isn't in it or doesn't own it. bob owns Fruit club, which alice reads alone and which is
// archived halfway; dev isn't his to own.
func TestARefusalNamesNoSpaceInSharingMode(t *testing.T) {
	t.Parallel()
	wk, _ := unnamedLists(t)
	wikitest.FileSettings(t, wk)
	bob := access.AsUser("bob")
	if _, err := wk.Spaces.MakeSpaceOp(bob, "secretlab", "Fruit club", []people.SpaceEntry{{Who: "alice", Role: people.SpaceReads}}); err != nil {
		t.Fatal(err)
	}
	var given, kept *access.Task
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Tasks.CreateListOp(ph, bob, "bench", false, false, "secretlab", ""); err != nil {
			t.Fatal(err)
		}
		given = wikitest.NewTask(ph, t, wk, "bob", "Write letter", false, "list", "dev/plum")
		kept = wikitest.NewTask(ph, t, wk, "bob", "Plan", false, "list", "secretlab/bench")
	})
	mux := http.NewServeMux()
	web(wk).tasksRoutes(mux)
	give, done := `{"tasks": [{"id": "`+given.ID+`", "assignee": "alice"}]}`, `{"completed": true}`
	const reads, archived = " but not change it: you read it alone. Ask one of its owners.", " is archived: nothing in it changes. Its owners unarchive it under Archived on Spaces."
	for _, c := range []struct {
		archive                 bool
		who, method, path, body string
		want, sharing           string
	}{
		{false, "bob", "POST", "batch-update", give, "alice isn't in the space dev: a task of its list #plum is given to one of its members",
			"alice isn't in the space (hidden): a task of its list (hidden) is given to one of its members"},
		{false, "alice", "PUT", kept.ID, done, "You can read Fruit club" + reads, "You can read (hidden)" + reads},
		{false, "bob", "POST", "lists", `{"name": "x", "for": "group:nosuch"}`, "You aren't in a space called nosuch: a space's list is its members', and you wouldn't see it",
			"You aren't in a space called nosuch: a space's list is its members', and you wouldn't see it"},
		{false, "bob", "POST", "lists", `{"name": "general", "for": "group:dev"}`,
			"#general takes the tasks of the space dev that lose their list, so only the space's owners give a list that name: choose another name, or ask one of them",
			"(hidden) takes the tasks of the space dev that lose their list, so only the space's owners give a list that name: choose another name, or ask one of them"},
		{true, "alice", "PUT", kept.ID, done, "Fruit club" + archived, "(hidden)" + archived},
		{false, "bob", "PUT", kept.ID, done, "Fruit club" + archived, "(hidden)" + archived},
		{false, "bob", "POST", "lists", `{"name": "x", "for": "group:secretlab"}`, "Fruit club" + archived, "(hidden)" + archived},
	} {
		if c.archive {
			if err := wk.Spaces.SpaceArchiveOp(bob, "secretlab", true); err != nil {
				t.Fatal(err)
			}
		}
		for _, sharing := range []bool{true, false} {
			r, w, want := httptest.NewRequest(c.method, "/api/tasks/"+c.path, strings.NewReader(c.body)), httptest.NewRecorder(), c.want
			if sharing {
				r.AddCookie(&http.Cookie{Name: sharingCookie, Value: "1"})
				want = c.sharing
			}
			mux.ServeHTTP(w, withUser(r, c.who))
			var got struct{ Error string }
			if json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Error != want {
				t.Errorf("%s, %s, sharing %v: %d %s, want %q", c.who, c.path, sharing, w.Code, w.Body, want)
			}
		}
	}
}

// An undo sent from Changes, or a restore from Deleted Pages, left open while
// the page's space was archived, is refused without the space's name in
// sharing mode.
func TestARefusedUndoOrRestoreNamesNoSpaceInSharingMode(t *testing.T) {
	t.Parallel()
	wk, do := brokenPastWeb(t)
	wikitest.FileSettings(t, wk)
	bob := access.AsUser("bob")
	if _, err := wk.Spaces.MakeSpaceOp(bob, "secretlab", "Fruit club", nil); err != nil {
		t.Fatal(err)
	}
	storetest.GitOn(t, wk.Store, "secretlab")
	text := "# Plan\n"
	wikitest.LandTexts(t, wk, "bob", "Create", map[string]*string{"secretlab/plan.md": &text})
	sha := regexp.MustCompile(`name="sha" value="([^"]+)"`).FindStringSubmatch(do("bob", "GET", "/changes?under=secretlab", nil).Body.String())
	if sha == nil {
		t.Fatal("Changes offers no undo")
	}
	wikitest.LandTexts(t, wk, "bob", "Delete", map[string]*string{"secretlab/plan.md": nil})
	restore := regexp.MustCompile(`action="(/restore-deleted/secretlab/[^"]+)"`).FindStringSubmatch(do("bob", "GET", "/page/_deleted", nil).Body.String())
	if restore == nil {
		t.Fatal("Deleted Pages offers no restore")
	}
	if err := wk.Spaces.SpaceArchiveOp(bob, "secretlab", true); err != nil {
		t.Fatal(err)
	}
	for who, space := range map[string]string{"bob": "Fruit club", "bob, sharing": "(hidden)"} {
		want := space + " is archived: nothing in it changes. Its owners unarchive it under Archived on Spaces."
		for door, form := range map[string]url.Values{"/changes/undo": {"sha": {html.UnescapeString(sha[1])}}, html.UnescapeString(restore[1]): {}} {
			w := do(who, "POST", door, form)
			if got := strings.TrimSpace(w.Body.String()); w.Code != http.StatusForbidden || got != want {
				t.Errorf("%s, %s: %d %.300s, want %q", who, door, w.Code, got, want)
			}
		}
	}
}

// In sharing mode the browser is told of each list of a private or made
// space, and of one set to Hide when sharing, that it isn't named unasked:
// the rule the list switcher goes by. Asked without a request all are named.
func TestTheBrowserIsToldWhichListsAreNotNamedUnasked(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
