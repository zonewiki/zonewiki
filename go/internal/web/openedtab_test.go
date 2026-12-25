package web

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
)

// openedTabView: the tabs the task app h says it opens on, as
// "<embed's own view=>|<source's Opens on>" (data-init-view,
// data-source-view), and that no default by the kind of view is drawn.
func openedTabView(t *testing.T, h string) string {
	t.Helper()
	if strings.Contains(h, "data-default-view") {
		t.Errorf("a default view is drawn:\n%s", h)
	}
	own, _ := tabsViewAttr(h, "data-init-view")
	source, _ := tabsViewAttr(h, "data-source-view")
	return own + "|" + source
}

// A list opens where its Opens on (view) says: a filter tab by its name,
// open as a keyword; a tab no longer there, or today where no tab is named
// so, is none (""), which the browser takes as the leftmost tab. An
// embed's own view= comes apart from it, so that the browser puts the tab
// it remembers between the two.
func TestAListOpensOnItsOpensOn(t *testing.T) {
	wk, sv := listTabsViewSetup(t)
	for _, c := range []struct{ view, embed, want string }{
		{"", "", "|"},
		{"Team_secret", "", "|Team secret"},
		{"due_SOON", "", "|Due soon"},
		{"open", "", "|open"},
		{"Gone", "", "|"},
		{"today", "", "|"},
		{"Team_secret", "view=open", "open|Team secret"},
		{"open", "view=Due_soon", "Due soon|open"},
		{"open", "view=today", "|open"},
	} {
		if c.view != "" {
			listTabsViewSet(t, wk, taskmodel.SharedOwner(), "team", "", map[string]string{"view": c.view})
		}
		bob := &shared.Req{User: access.AsUser("bob")} // a request reads the lists once
		l, ok := tasksyntax.ResolveList("team", sv.wk.Tasks.TaskListsFor(bob))
		if !ok {
			t.Fatal("bob doesn't see team")
		}
		params := l.Params
		if c.embed != "" {
			on := tasksyntax.ParseTasksParams("list=team " + c.embed)
			on.Src = &wiki.EmbedSrc{Index: 0, Raw: "list=team " + c.embed}
			params = listEmbedParams(l, on)
		}
		if got := openedTabView(t, sv.buildTasksEmbed(bob, params, 0, false, "", "", "")); got != c.want {
			t.Errorf("view=%q, embed %q: opens on %q, want %q", c.view, c.embed, got, c.want)
		}
	}
	// today is the tab named Today, once there is one.
	listTabsViewSet(t, wk, taskmodel.SharedOwner(), "team", `[{"name": "Backlog", "open": "1"}, {"name": "Today", "filter": "by:today"}]`, map[string]string{"view": "today"})
	if got := openedTabView(t, listTabsViewOf(sv, &shared.Req{User: access.AsUser("bob")}, "team", false)); got != "|Today" {
		t.Errorf("view=today with a tab Today: %q", got)
	}
}

// My tasks, the Inbox and All tasks have no default of their own either:
// My tasks opens where its Opens on says, else as none, whatever kind of
// view it is.
func TestMyTasksOpensOnItsOpensOnAlone(t *testing.T) {
	wk, sv := listTabsViewSetup(t)
	alice := access.AsUser("alice")
	tabsViewSave(t, wk, alice, tasksyntax.MineTabs, "Open", "Now=by:today", "Later=by:+7")
	if got := openedTabView(t, sv.buildTasksEmbed(&shared.Req{User: alice}, wk.Tasks.MineParams(alice), 0, false, "", "", "")); got != "|" {
		t.Errorf("My tasks with no Opens on: %q", got)
	}
	if err := wk.Tasks.SetMineParams(alice, wk.Tasks.MineParams(alice).Src.Raw, map[string]string{"view": "Later"}); err != nil {
		t.Fatal(err)
	}
	if got := openedTabView(t, sv.buildTasksEmbed(&shared.Req{User: alice}, wk.Tasks.MineParams(alice), 0, false, "", "", "")); got != "|Later" {
		t.Errorf("My tasks opening on Later: %q", got)
	}
	tabsViewSave(t, wk, alice, tasksyntax.MineTabs, "Open", "Now=by:today")
	if got := openedTabView(t, sv.buildTasksEmbed(&shared.Req{User: alice}, wk.Tasks.MineParams(alice), 0, false, "", "", "")); got != "|" {
		t.Errorf("My tasks whose Opens on is gone: %q", got)
	}
	for name, p := range map[string]wiki.TasksParams{"the Inbox": sv.wk.Tasks.InboxParams(alice), "All tasks": sv.wk.Tasks.AllParams(alice)} {
		if got := openedTabView(t, sv.buildTasksEmbed(&shared.Req{User: alice}, p, 0, false, "", "", "")); got != "|" {
			t.Errorf("%s opens on %q", name, got)
		}
	}
}

// What a view= no tab has is logged with: the page or the list, but not
// where the reader isn't shown the set it was written for (a box of each
// reader's own tabs on a page, a list they don't see, All tasks to who
// isn't shown everyone's).
func TestOpenedTabLogsOnlyWhereTheSetIsShown(t *testing.T) {
	_, sv := listTabsViewSetup(t)
	alice := &shared.Req{User: access.AsUser("alice")}
	team, _ := tasksyntax.ResolveList("team", sv.wk.Tasks.TaskListsFor(alice))
	none := wiki.ListInfo{}
	for _, c := range []struct {
		name       string
		rq         *shared.Req
		params     string
		page       string
		list       wiki.ListInfo
		shown, own bool
		want       string
	}{
		{"a list's page", alice, "list=team", "", team, true, false, "/tasks list=team"},
		{"a list on a page", alice, "list=team", "notes", team, true, false, "notes"},
		{"My tasks", alice, "mine=1", "", none, false, true, "/tasks list="},
		{"My tasks on a page", alice, "mine=1", "notes", none, false, true, ""},
		{"the Inbox on a page", alice, "list=inbox", "notes", none, false, true, ""},
		{"a list not seen", alice, "list=elsewhere", "notes", none, false, false, ""},
		{"All tasks", alice, "", "", none, false, false, "/tasks list="},
		{"All tasks to a visitor", &shared.Req{User: asker.Asker{Name: store.Visitor}}, "", "notes", none, false, false, ""},
	} {
		if got := sv.openedWhere(c.rq, tasksyntax.ParseTasksParams(c.params), c.page, c.list, c.shown, c.own); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
