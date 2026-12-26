package web

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// A viewer has no My tasks (access.HasMyTasks), nor has a name the
// settings don't know: list=mine is All tasks to them, on /tasks and in an
// embed, the Tasks links go to All tasks and the switcher has no My tasks.
// An editor keeps hers.
func TestAViewerHasNoMyTasks(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob", "carol")
	wk.Store.Settings().Users["bob"].Role = people.RoleAdmin
	wk.Store.Settings().Users["carol"].Role = people.RoleViewer
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		wikitest.TeamList(ph, t, wk, "bob")
	})
	sv := web(wk)
	for _, c := range []struct {
		name string
		mine bool
	}{{"alice", true}, {"bob", true}, {"carol", false}, {"zed", false}} {
		rq := &shared.Req{User: access.AsUser(c.name)}
		lists := sv.wk.Tasks.TaskListsFor(rq)
		if got := sv.wk.Tasks.HasMine(rq.Who()); got != c.mine {
			t.Errorf("%s: HasMine %v", c.name, got)
		}
		scope := paramsScope(mineScopeParams, lists, sv.wk.Tasks.HasMine(rq.Who()))
		if (scope == tasksyntax.MineScope) != c.mine || !c.mine && scope != "" {
			t.Errorf("%s: list=mine's scope %q", c.name, scope)
		}
		href, place := sv.sidebarOf(rq, "", wiki.Place{}).Tasks.Href(), sv.wk.Tasks.PlaceHrefFor(rq, "mine")
		if c.mine && (href != tasklogic.MineHref || place != tasklogic.MineHref) || !c.mine && (href != "/tasks" || place != "") {
			t.Errorf("%s: the Tasks links %q, mine's place %q", c.name, href, place)
		}
		pills := sv.taskPlaces(rq)
		if hasMine := len(pills) > 0 && pills[0].Key == "mine"; hasMine != c.mine {
			t.Errorf("%s: the switcher's My tasks %v", c.name, hasMine)
		}
		_, embeds := sv.processTasksEmbeds(rq, "[[tasks: list=mine]]", "plans", true)
		if len(embeds) != 1 || strings.Contains(embeds[0].html, "data-init-mine") != c.mine {
			t.Errorf("%s: a list=mine embed: %d, data-init-mine not %v", c.name, len(embeds), c.mine)
		}
		if !c.mine && len(embeds) == 1 && strings.Contains(embeds[0].html, "data-settings-mine") {
			t.Errorf("%s: a list=mine embed offers My tasks' settings", c.name)
		}
	}
	// The Tasks links go back to the list /tasks showed last, for a viewer
	// too; else to All tasks.
	for name, want := range map[string]string{"carol": "/tasks?list=team", "alice": "/tasks?list=team"} {
		rq := &shared.Req{User: access.AsUser(name), TasksPlace: "list:team"}
		if got := sv.sidebarOf(rq, "", wiki.Place{}).Tasks.Href(); got != want {
			t.Errorf("%s's Tasks links from team: %q", name, got)
		}
	}
	// What the routes answer for list=mine (and ?lists= naming it): All
	// tasks to a viewer, even a list's tasks left out of My tasks.
	if err := wk.Tasks.SetListSettingsOp(access.AsUser("bob"), "team", map[string]string{"home": "off"}); err != nil {
		t.Fatal(err)
	}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		wikitest.NewTask(ph, t, wk, "bob", "Plan the week", false, "list", "team")
	})
	for _, target := range []string{"/api/tasks?list=mine", "/api/tasks?lists=%7Cmine", "/api/tasks/export?list=mine", "/api/tasks?list=all"} {
		w := team15aGet(t, wk, "carol", target)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "Plan the week") {
			t.Errorf("a viewer's %s: %d %.200s", target, w.Code, w.Body.String())
		}
	}
	for _, target := range []string{"/api/tasks/export?list=mine", "/api/tasks/export?lists=%7Cmine"} {
		if cd := team15aGet(t, wk, "carol", target).Header().Get("Content-Disposition"); !strings.Contains(cd, "zone-tasks-all-") {
			t.Errorf("a viewer's export of %s: %q", target, cd)
		}
	}
	if w := team15aGet(t, wk, "alice", "/api/tasks?list=mine"); w.Code != 200 || strings.Contains(w.Body.String(), "Plan the week") {
		t.Errorf("an editor's My tasks holds the list's backlog: %d", w.Code)
	}
	// /tasks?list=mine: All tasks, at /tasks, for a viewer; My tasks for an editor.
	if w := team15aGet(t, wk, "carol", "/tasks?list=mine&view=open"); w.Code != 302 || w.Header().Get("Location") != "/tasks?view=open" {
		t.Errorf("a viewer's /tasks?list=mine: %d %q", w.Code, w.Header().Get("Location"))
	}
	if w := team15aGet(t, wk, "alice", "/tasks?list=mine"); w.Code != 200 || !strings.Contains(w.Body.String(), "<h1>My tasks") {
		t.Errorf("an editor's /tasks?list=mine: %d", w.Code)
	}
}
