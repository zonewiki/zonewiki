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
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// hiddenListTask: a wiki with a task "Write letter" of alice's in the list
// team.
func hiddenListTask(t *testing.T) (*Server, *access.Task) {
	wk, sv := listTabsViewSetup(t)
	var task *access.Task
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		task = wikitest.NewTask(ph, t, wk, "alice", "Write letter", false, "list", "team")
	})
	return sv, task
}

// unnamedLists: brokenPastWeb with three lists of bob's: herbs in the main
// space, his own diary, left out of his My tasks, and dev's plum.
func unnamedLists(t *testing.T) (*wiki.Wiki, func(user, target string) string) {
	t.Helper()
	wk, do := brokenPastWeb(t)
	bob := access.AsUser("bob")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		for name, group := range map[string]string{"herbs": "", "diary": "", "plum": "dev"} {
			if _, err := wk.Tasks.CreateListOp(ph, bob, name, name == "diary", false, group, ""); err != nil {
				t.Fatal(name, err)
			}
		}
	})
	if err := wk.Tasks.SetListSettingsOp(bob, "private/diary", map[string]string{"home": "off"}); err != nil {
		t.Fatal(err)
	}
	return wk, func(user, target string) string {
		w := do(user, "GET", target, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%q, %s: %d", user, target, w.Code)
		}
		return w.Body.String()
	}
}

// A refusal of the tasks' API reads the same with sharing mode on and off:
// it names the list and the space it is about (names are no content).
func TestATasksRefusalReadsTheSameInSharingMode(t *testing.T) {
	t.Parallel()
	wk, _ := unnamedLists(t)
	var given *access.Task
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		given = wikitest.NewTask(ph, t, wk, "bob", "Write letter", false, "list", "dev/plum")
	})
	mux := http.NewServeMux()
	web(wk).tasksRoutes(mux)
	for _, c := range []struct{ path, body, want string }{
		{"batch-update", `{"tasks": [{"id": "` + given.ID + `", "assignee": "alice"}]}`,
			"alice isn't in the space dev: a task of its list #plum is given to one of its members"},
		{"lists", `{"name": "herbs"}`, "There is a list #herbs already"},
		{"lists", `{"name": "x", "for": "group:nosuch"}`, "You aren't in a space called nosuch: a space's list is its members', and you wouldn't see it"},
	} {
		for _, sharing := range []string{"0", "1"} {
			r, w := httptest.NewRequest("POST", "/api/tasks/"+c.path, strings.NewReader(c.body)), httptest.NewRecorder()
			r.AddCookie(&http.Cookie{Name: sharingCookie, Value: sharing})
			mux.ServeHTTP(w, withUser(r, "bob"))
			var got struct{ Error string }
			if json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Error != c.want {
				t.Errorf("%s, sharing %s: %d %s, want %q", c.path, sharing, w.Code, w.Body, c.want)
			}
		}
	}
}

// An undo sent from Changes, or a restore from Deleted Pages, left open while
// the page's space was archived, is refused with the space's name, in
// sharing mode too.
func TestARefusedUndoOrRestoreNamesItsSpaceInSharingMode(t *testing.T) {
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
	const want = "Fruit club is archived: nothing in it changes. Its owners unarchive it under Archived on Spaces."
	for _, who := range []string{"bob", "bob, sharing"} {
		for door, form := range map[string]url.Values{"/changes/undo": {"sha": {html.UnescapeString(sha[1])}}, html.UnescapeString(restore[1]): {}} {
			w := do(who, "POST", door, form)
			if got := strings.TrimSpace(w.Body.String()); w.Code != http.StatusForbidden || got != want {
				t.Errorf("%s, %s: %d %.300s, want %q", who, door, w.Code, got, want)
			}
		}
	}
}

// A task's list is named and linked to while sharing as with sharing off,
// whosever space it is in: beside a page's task (a [[task:]] chip, Linked
// tasks, a section's), in a search's result, in the line of My tasks with
// the lists left out of it, and in the place of a box of a list not there.
func TestATasksListIsNamedWhileSharing(t *testing.T) {
	t.Parallel()
	wk, get := unnamedLists(t)
	sv, bob := web(wk), access.AsUser("bob")
	for _, ref := range []string{"herbs", "private/diary", "dev/plum"} {
		var task *access.Task
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
			task = wikitest.NewTask(ph, t, wk, "bob", "Write letter", false, "list", ref)
		})
		links := []wiki.TaskLink{{ID: task.ID, Title: task.Title, List: task.List, Owner: task.Owner, Anchor: "plan"}}
		for _, sharing := range []bool{false, true} {
			rq := &shared.Req{User: bob, Sharing: sharing}
			found, err := json.Marshal(sv.doSearch(rq, "letter", false, 5, false))
			if err != nil {
				t.Fatal(err)
			}
			for view, got := range map[string]string{
				"chip":         sv.renderNotes(rq, []noteText{{"See [[task:" + task.ID + "]]", place.FromNowhere()}}, false)[0],
				"linked tasks": sv.linkSections(rq, nil, links)[0].Links[0].Href,
				"section":      sv.sectionTaskChips(rq, links)["plan"],
				"search":       string(found),
			} {
				if !strings.Contains(got, "task="+task.ID) || !strings.Contains(strings.ReplaceAll(got, "%2F", "/"), "list="+ref) {
					t.Errorf("%s of a task in %s, sharing %v: %s", view, ref, sharing, got)
				}
			}
		}
	}
	for _, who := range []string{"bob", "bob, sharing"} {
		_, line, _ := strings.Cut(get(who, "/tasks?list=mine"), `tasks-mine-line">`) // the switcher links the list too
		if line, _, _ = strings.Cut(line, "</p>"); !strings.Contains(line, `href="/tasks?list=private/diary"`) {
			t.Errorf("%s: the list left out of My tasks isn't linked in its line: %s", who, line)
		}
	}
	if got := sv.noListHTML(&shared.Req{User: bob, Sharing: true}, "nosuch", "", 0); !strings.Contains(got, "#nosuch") {
		t.Errorf("sharing, no such list: %s", got)
	}
}
