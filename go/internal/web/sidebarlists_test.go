package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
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

var listPinRE = regexp.MustCompile(`aria-checked="(true|false)" data-pin="list:[^"]*"><span class="lists-rail-name">([^<]*)</span>`)

// listPins: the rows of Pin lists on body, a pinned one's with a ^; "" where
// the heading Tasks has no pin.
func listPins(body string) string {
	if !strings.Contains(body, "</button>\n"+`<button type="button" class="nav-pin" aria-haspopup="menu" aria-expanded="false" aria-label="Pin lists to the sidebar"`) {
		return strings.Repeat("rows without a pin", strings.Count(body, `data-module="pin-lists"`))
	}
	var rows []string
	for _, m := range listPinRE.FindAllStringSubmatch(body, -1) {
		rows = append(rows, m[2]+map[string]string{"true": "^", "false": ""}[m[1]])
	}
	return strings.Join(rows, " · ")
}

// On /tasks the lists stand in the sidebar, under Tasks: those the reader
// sees (alice reads and writes nothing, dana is in no space), no other's
// private one, the same while sharing but for the Inbox, an
// archived space's too; the pins to drag, and Pin lists with every list, for who
// may pin. Every other view has My tasks, or All tasks, and
// the view last shown.
func TestTheSidebarHasTheTaskListsOnTheTasksPageAlone(t *testing.T) {
	t.Parallel()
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
	wk.Store.Settings().Users["alice"].Role = people.RoleViewer
	wikitest.Set(t, &wk.Store.Cfg.Public, store.PublicView)
	check := func(who, target, want, pins string) {
		t.Helper()
		body := do(who, "GET", target, nil).Body.String()
		if got, ok := sidebarLists(body); got != want || !ok {
			t.Errorf("%q, %s: %v %s\nwant %s", who, target, ok, got, want)
		}
		if got := strings.Contains(body, `<nav class="lists-rail" aria-label="Task lists" data-reorder>`); got != (pins != "") {
			t.Errorf("%q, %s: pins to drag: %v", who, target, got)
		}
		if got := listPins(body); got != pins {
			t.Errorf("%q, %s: Pin lists has %s\nwant %s", who, target, got, pins)
		}
	}
	check("bob", "/tasks?list=team", "My tasks · Inbox* · All tasks · [team] · zeta / seeds+ · dev / plum+ · Private / diary* · hush", "hush · team^ · dev / plum · Private / diary · zeta / seeds^")
	check("bob, sharing", "/tasks", "My tasks · [All tasks] · team · zeta / seeds+ · dev / plum+ · Private / diary* · hush", "")
	check("alice", "/tasks", "[All tasks] · zeta / seeds+ · hush · team", "")
	check("dana", "/tasks?list=mine", "[My tasks] · Inbox* · All tasks · hush · team", "hush · team")
	gitDoorSpaceFile(t, wk, "dev", "title = Moonlit quince\narchived = yes\nmembers = bob:owns\n")
	check("bob", "/tasks", "My tasks · Inbox* · [All tasks] · team · zeta / seeds+ · Moonlit quince / plum+ · Private / diary* · hush", "hush · team^ · Moonlit quince / plum · Private / diary · zeta / seeds^")
	for _, who := range []string{"bob", "alice", "dana", ""} {
		for _, target := range []string{"/page/main/p", "/changes", "/updates", "/notes", "/spaces", "/search"} {
			body := do(who, "GET", target, nil).Body.String()
			want := map[string]string{"bob": "My tasks", "alice": "All tasks", "dana": "My tasks"}[who]
			if got, _ := sidebarLists(body); got != want || strings.Contains(body, "lists-rail-place") || listPins(body) != "" {
				t.Errorf("%q: %s has the task lists %q, want %q", who, target, got, want)
			}
		}
	}
	if body := do("", "GET", "/tasks", nil).Body.String(); strings.Contains(body, "lists-rail") || strings.Contains(body, "team") {
		t.Error("a visitor reads the lists")
	}
}

// The unpinned lists are folded under More lists, from eight on with the
// find field: open when the page shows one of them, shut for a pin, a view
// or all tasks; fewer are open too where nothing is pinned.
func TestManyTaskListsAreFoldedInTheSidebar(t *testing.T) {
	t.Parallel()
	places := make([]TaskPlace, moreFilterFrom)
	for _, c := range []struct {
		more       TasksMore
		has, hasnt string
	}{
		{TasksMore{Lists: places, Filter: true}, `<details class="lists-rail-group lists-rail-rest"><summary class="lists-rail-more">More lists<`, `lists-rail-head`},
		{TasksMore{Lists: places, Filter: true, Current: true}, `lists-rail-rest" open><summary`, `lists-rail-head`},
		{TasksMore{Lists: places, Filter: true, Current: true, All: true}, `lists-rail-rest"><summary`, ` open>`},
		{TasksMore{Lists: places, Others: places, Filter: true}, `<p class="lists-rail-head">Your lists</p>`, ` open>`},
		{TasksMore{Lists: places[:3], Current: true}, `lists-rail-rest" open><summary`, `lists-rail-head`},
		{TasksMore{Lists: places[:3]}, `lists-rail-rest" open><summary`, `lists-rail-head`},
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

// Away from /tasks the sidebar has My tasks with the Tasks link's counts, and
// the view the link goes back to where that is another, without a number:
// one its reader sees now, called as on the Tasks page, and the same while
// sharing. On /tasks without a list the first line is the view's.
func TestTheSidebarHasTheLastTaskViewEverywhere(t *testing.T) {
	t.Parallel()
	wk, _ := brokenPastWeb(t)
	h := web(wk).NewHandler()
	at := func(who, path, cookies string) (string, string) {
		w := gatesDo(t, h, "GET", "localhost:5000", path, http.Header{"Cookie": {gateSession(t, wk, who).String() + "; " + cookies}}, nil)
		lists, _ := sidebarLists(w.Body.String())
		return lists, w.Body.String()
	}
	if got, _ := at("bob", "/tasks", ""); got != "[All tasks]" {
		t.Errorf("without a list /tasks has %q", got)
	}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		for _, l := range []struct {
			name, group string
			private     bool
		}{{"team", "", false}, {"herbs", "", false}, {"diary", "", true}, {"plum", "dev", false}} {
			if _, err := wk.Tasks.CreateListOp(ph, access.AsUser("bob"), l.name, l.private, false, l.group, ""); err != nil {
				t.Fatal(l.name, err)
			}
		}
	})
	link := regexp.MustCompile(`<a href="([^"]*)"[^>]*data-module="tasks"|data-module="tasks"[^>]* href="([^"]*)"`)
	for _, c := range []struct{ who, cookies, want string }{
		{"bob", "", "My tasks"},
		{"bob", "zone-tasks-place=mine", "My tasks"},
		{"bob", "zone-tasks-place=all", "My tasks · All tasks"},
		{"bob", "zone-tasks-place=inbox", "My tasks · Inbox*"},
		{"bob", "zone-tasks-place=list%3Ateam", "My tasks · team"},
		{"bob", "zone-tasks-place=list%3Anope", "My tasks"},
		{"bob", "zone-tasks-place=list%3Aherbs; zone-sharing=1", "My tasks · herbs"},
		{"bob", "zone-tasks-place=list%3Aprivate%2Fdiary", "My tasks · Private / diary*"},
		{"bob", "zone-tasks-place=list%3Aprivate%2Fdiary; zone-sharing=1", "My tasks · Private / diary*"},
		{"bob", "zone-tasks-place=list%3Adev%2Fplum", "My tasks · dev / plum+"},
		{"bob", "zone-tasks-place=list%3Adev%2Fplum; zone-sharing=1", "My tasks · dev / plum+"},
	} {
		got, body := at(c.who, "/page/main/p", c.cookies)
		if got != c.want {
			t.Errorf("%s, %q: %s, want %s", c.who, c.cookies, got, c.want)
		}
		_, under, _ := strings.Cut(body, `<div class="nav-lists">`)
		under, _, _ = strings.Cut(under, `</nav>`)
		if strings.Count(under, `class="module-counts"`) != 1 || strings.Contains(under, "aria-current") {
			t.Errorf("%q: not one line with counts, or a current one, in\n%s", c.cookies, under)
		}
		// The Tasks links go to the line's view.
		if place, sharing := strings.CutSuffix(c.cookies, "; zone-sharing=1"); sharing {
			ref, _ := url.QueryUnescape(strings.TrimPrefix(place, "zone-tasks-place=list%3A"))
			if m := link.FindStringSubmatch(body); m == nil || m[1]+m[2] != "/tasks?list="+ref {
				t.Errorf("%q: the Tasks link is %q, want the list %s", c.cookies, m, ref)
			}
		}
	}
}
