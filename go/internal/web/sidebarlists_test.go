package web

import (
	"regexp"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki/wikitest"
)

var sidebarListRE = regexp.MustCompile(`(?s)<a href="([^"]*)" class="(lists-rail-item[^"]*)"[^>]*?(?: \((only you see it|the space [^)]*)\))?"( aria-current="page")?><span class="lists-rail-name">([^<]*)</span>`)

// sidebarLists: the names of the lists body's sidebar has, one's own with
// its lock (*), a space's marked (+), the current one in brackets; ok: they
// stand in the sidebar, right under Tasks.
func sidebarLists(body string) (lists string, ok bool) {
	_, nav, _ := strings.Cut(body, `id="the.sidebar">`)
	nav, _, _ = strings.Cut(nav, `<main`)
	_, under, _ := strings.Cut(nav, `data-module="tasks"`)
	line, under, ok := strings.Cut(under, `<div class="nav-lists">`)
	under, _, _ = strings.Cut(under, `<a href="/notes"`)
	var names []string
	for _, m := range sidebarListRE.FindAllStringSubmatch(under, -1) {
		name := m[5]
		if strings.HasPrefix(m[3], "only you") {
			name += "*"
		} else if m[3] != "" {
			name += "+"
		}
		if m[4] != "" {
			name = "[" + name + "]"
		}
		names = append(names, name)
	}
	return strings.Join(names, " · "), ok && strings.Count(line, "</a>") == 1 && strings.Count(body, `class="lists-rail"`) == strings.Count(under, `class="lists-rail"`)
}

// On /tasks the lists stand in the sidebar, under Tasks: those the reader
// sees (alice reads and writes nothing, dana is in no space), no other's
// private one, no hidden one while sharing, an archived space's too; the pins
// to drag for who may pin. Every other view has none.
func TestTheSidebarHasTheTaskListsOnTheTasksPageAlone(t *testing.T) {
	wk, do := brokenPastWeb(t)
	bob := access.AsUser("bob")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		for _, l := range []struct {
			name, group  string
			private, pin bool
		}{{"team", "", false, true}, {"hush", "", false, false}, {"diary", "", true, false}, {"plum", "dev", false, false}, {"seeds", "zeta", false, true}} {
			if _, err := wk.Tasks.CreateListOp(ph, bob, l.name, l.private, l.pin, l.group, ""); err != nil {
				t.Fatal(l.name, err)
			}
		}
	})
	for _, hidden := range []string{"team", "hush"} { // a pin, and one under More
		listTabsViewSet(t, wk, taskmodel.SharedOwner(), hidden, "", map[string]string{"noshare": "1"})
	}
	wk.Store.Settings().Users["alice"].Role = people.RoleViewer
	wikitest.Set(t, &wk.Store.Cfg.Public, store.PublicView)
	check := func(who, target, want string, drag bool) {
		t.Helper()
		body := do(who, "GET", target, nil).Body.String()
		if got, ok := sidebarLists(body); got != want || !ok {
			t.Errorf("%q, %s: %v %s\nwant %s", who, target, ok, got, want)
		}
		if got := strings.Contains(body, `<nav class="lists-rail" aria-label="Task lists" data-reorder>`); got != drag {
			t.Errorf("%q, %s: pins to drag: %v", who, target, got)
		}
	}
	check("bob", "/tasks?list=team", "My tasks · Inbox* · All tasks · [team] · zeta / seeds+ · dev / plum+ · Private / diary* · hush", true)
	check("bob, sharing", "/tasks", "My tasks · [All tasks] · zeta / seeds+ · dev / plum+ · Private / diary*", false)
	check("alice", "/tasks", "[All tasks] · zeta / seeds+ · hush · team", false)
	check("dana", "/tasks?list=mine", "[My tasks] · Inbox* · All tasks · hush · team", true)
	wikitest.Set(t, &people.ReloadEvery, 0)
	gitDoorSpaceFile(t, wk, "dev", "title = Moonlit quince\narchived = yes\nmembers = bob:owns\n")
	check("bob", "/tasks", "My tasks · Inbox* · [All tasks] · team · zeta / seeds+ · Moonlit quince / plum+ · Private / diary* · hush", true)
	for _, who := range []string{"bob", "alice", "dana", ""} {
		for _, target := range []string{"/page/main/p", "/", "/updates", "/notes", "/spaces", "/search"} {
			if body := do(who, "GET", target, nil).Body.String(); strings.Contains(body, "nav-lists") || strings.Contains(body, "lists-rail") {
				t.Errorf("%q: %s has the task lists", who, target)
			}
		}
	}
	if body := do("", "GET", "/tasks", nil).Body.String(); strings.Contains(body, "lists-rail") || strings.Contains(body, "team") {
		t.Error("a visitor reads the lists")
	}
}

// From eight unpinned lists on they are folded under More lists, with the
// find field: open when the page shows one of them, shut for a pin, a view
// or all tasks. Fewer aren't folded.
func TestManyTaskListsAreFoldedInTheSidebar(t *testing.T) {
	places := make([]TaskPlace, moreFilterFrom)
	for _, c := range []struct {
		more       TasksMore
		has, hasnt string
	}{
		{TasksMore{Lists: places, Filter: true}, `<details class="lists-rail-group lists-rail-rest"><summary class="lists-rail-more">More lists<`, `lists-rail-head`},
		{TasksMore{Lists: places, Filter: true, Current: true}, `lists-rail-rest" open><summary`, `lists-rail-head`},
		{TasksMore{Lists: places, Filter: true, Current: true, All: true}, `lists-rail-rest"><summary`, ` open>`},
		{TasksMore{Lists: places, Others: places, Filter: true}, `<p class="lists-rail-head">Your lists</p>`, ` open>`},
		{TasksMore{Lists: places[:3], Current: true}, `<div class="lists-rail-group lists-rail-rest"><p class="lists-rail-head">Lists</p>`, `<details`},
	} {
		var b strings.Builder
		if err := views["tasks_page.html"].ExecuteTemplate(&b, "nav_lists", &tasksPageView{More: &c.more}); err != nil {
			t.Fatal(err)
		}
		got := b.String()
		if !strings.Contains(got, c.has) || strings.Contains(got, c.hasnt) || strings.Contains(got, "lists-rail-filter") != c.more.Filter {
			t.Errorf("%+v: no %s, or %s, in\n%s", c.more, c.has, c.hasnt, got)
		}
	}
}
