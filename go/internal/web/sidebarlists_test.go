package web

import (
	"net/http"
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
// private one, none hidden and none but the main space's while sharing, an
// archived space's too; the pins to drag for who may pin. Every other view has My tasks, or All tasks, and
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
	check("bob, sharing", "/tasks", "My tasks · [All tasks]", false)
	check("alice", "/tasks", "[All tasks] · zeta / seeds+ · hush · team", false)
	check("dana", "/tasks?list=mine", "[My tasks] · Inbox* · All tasks · hush · team", true)
	gitDoorSpaceFile(t, wk, "dev", "title = Moonlit quince\narchived = yes\nmembers = bob:owns\n")
	check("bob", "/tasks", "My tasks · Inbox* · [All tasks] · team · zeta / seeds+ · Moonlit quince / plum+ · Private / diary* · hush", true)
	for _, who := range []string{"bob", "alice", "dana", ""} {
		for _, target := range []string{"/page/main/p", "/changes", "/updates", "/notes", "/spaces", "/search"} {
			body := do(who, "GET", target, nil).Body.String()
			want := map[string]string{"bob": "My tasks", "alice": "All tasks", "dana": "My tasks"}[who]
			if got, _ := sidebarLists(body); got != want || strings.Contains(body, "lists-rail-place") {
				t.Errorf("%q: %s has the task lists %q, want %q", who, target, got, want)
			}
		}
	}
	if body := do("", "GET", "/tasks", nil).Body.String(); strings.Contains(body, "lists-rail") || strings.Contains(body, "team") {
		t.Error("a visitor reads the lists")
	}
}

// In sharing mode the list switcher, the row of pills and the sidebar's lines,
// has one line, All your lists, for the lists of private and made spaces: it
// reads the same with any of them, with none and on the page of one, so not
// even that there is one shows. The main space's are named as ever.
func TestTheListSwitcherFoldsTheSpacesListsWhileSharing(t *testing.T) {
	t.Parallel()
	wk, do := brokenPastWeb(t)
	makeLists := func(private bool, group string, names ...string) {
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
			for i, name := range names { // the first pinned, the second under More
				if _, err := wk.Tasks.CreateListOp(ph, access.AsUser("bob"), name, private, i == 0, group, ""); err != nil {
					t.Fatal(name, err)
				}
			}
		})
	}
	switcher := func(who, target string) string { // both of its places
		body := do(who, "GET", target, nil).Body.String()
		var both []string
		for _, start := range []string{`<nav class="lists-rail"`, `<nav class="tasks-places"`} {
			_, after, ok := strings.Cut(body, start)
			if nav, _, _ := strings.Cut(after, "</nav>"); ok {
				both = append(both, nav)
			}
		}
		if len(both) != 2 {
			t.Fatalf("%q, %s: the switcher is in %d places", who, target, len(both))
		}
		return strings.Join(both, "\n")
	}
	const line = `>All your lists</span>`
	if got := switcher("bob, sharing", "/tasks"); strings.Count(got, line) != 2 {
		t.Errorf("without a list, sharing: no line in\n%s", got)
	}
	// Its pill My tasks opens My tasks there too, not All tasks, which would
	// say that there is no list.
	for who, want := range map[string]int{"bob": 302, "bob, sharing": 200} {
		if got := do(who, "GET", "/tasks?list=mine", nil).Code; got != want {
			t.Errorf("%q, My tasks without a list: %d, not %d", who, got, want)
		}
	}
	makeLists(false, "", "herbs", "salt")
	before := map[string]string{}
	for _, target := range []string{"/tasks", "/tasks?list=mine", "/tasks?list=herbs", "/tasks?list=salt"} {
		before[target] = switcher("bob, sharing", target)
		if got := before[target]; strings.Count(got, line) != 2 || strings.Count(got, `data-place="list:herbs"`) != 2 || strings.Count(got, `data-place="list:salt"`) != 2 {
			t.Errorf("%s, sharing: not the main space's lists and one line in\n%s", target, got)
		}
	}
	makeLists(true, "", "diary", "letters")
	makeLists(false, "dev", "plum", "quince")
	makeLists(false, "zeta", "seeds", "bulbs")
	for target, want := range before {
		if got := switcher("bob, sharing", target); got != want {
			t.Errorf("%s, sharing: the switcher tells of the spaces' lists:\n%s\nwithout them\n%s", target, got, want)
		}
	}
	all := regexp.MustCompile(`data-place="list:(?:private/(?:diary|letters)|dev/(?:plum|quince)|zeta/(?:seeds|bulbs))"`)
	if got := switcher("bob", "/tasks"); len(all.FindAllString(got, -1)) != 12 || strings.Contains(got, line) {
		t.Errorf("out of sharing mode a list is missing, or folded, in\n%s", got)
	}
	named := regexp.MustCompile(`diary|letters|plum|quince|seeds|bulbs|dev|zeta|Private|aria-current`)
	for _, target := range []string{"/tasks?list=private/diary", "/tasks?list=private/letters", "/tasks?list=dev/plum", "/tasks?list=zeta/bulbs"} {
		if got := switcher("bob, sharing", target); named.MatchString(got) || strings.Count(got, line) != 2 {
			t.Errorf("%s, sharing: the switcher has %q in\n%s", target, named.FindString(got), got)
		}
	}
	for who, want := range map[string]bool{"bob": true, "bob, sharing": false} {
		body := do(who, "GET", "/api/tasks/due-count?places=1", nil).Body.String()
		if !strings.Contains(body, `"list:herbs"`) || strings.Contains(body, "diary") != want || strings.Contains(body, "plum") != want {
			t.Errorf("%q: the pills' counts: %s", who, body)
		}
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
// one its reader sees now, called as on the Tasks page; while sharing none
// hidden, and no list but the main space's. On /tasks without a list the first line is the view's.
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
	listTabsViewSet(t, wk, taskmodel.SharedOwner(), "team", "", map[string]string{"noshare": "1"})
	link := regexp.MustCompile(`<a href="([^"]*)"[^>]*data-module="tasks"|data-module="tasks"[^>]* href="([^"]*)"`)
	for _, c := range []struct{ who, cookies, want string }{
		{"bob", "", "My tasks"},
		{"bob", "zone-tasks-place=mine", "My tasks"},
		{"bob", "zone-tasks-place=all", "My tasks · All tasks"},
		{"bob", "zone-tasks-place=inbox", "My tasks · Inbox*"},
		{"bob", "zone-tasks-place=list%3Ateam", "My tasks · team"},
		{"bob", "zone-tasks-place=list%3Ateam; zone-sharing=1", "My tasks"},
		{"bob", "zone-tasks-place=list%3Anope", "My tasks"},
		{"bob", "zone-tasks-place=list%3Aherbs; zone-sharing=1", "My tasks · herbs"},
		{"bob", "zone-tasks-place=list%3Aprivate%2Fdiary", "My tasks · Private / diary*"},
		{"bob", "zone-tasks-place=list%3Aprivate%2Fdiary; zone-sharing=1", "My tasks"},
		{"bob", "zone-tasks-place=list%3Adev%2Fplum", "My tasks · dev / plum+"},
		{"bob", "zone-tasks-place=list%3Adev%2Fplum; zone-sharing=1", "My tasks"},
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
		// The Tasks links go to the line's view, so while sharing no address
		// on the page names a list the lines don't.
		if strings.Contains(c.cookies, "zone-sharing=1") {
			to := "/tasks?list=mine"
			if strings.Contains(c.cookies, "herbs") {
				to = "/tasks?list=herbs"
			}
			if m := link.FindStringSubmatch(body); m == nil || m[1]+m[2] != to {
				t.Errorf("%q: the Tasks link is %q, want %s", c.cookies, m, to)
			}
			if named := regexp.MustCompile(`(diary|plum|list=team)[^"]*`).FindString(body); named != "" {
				t.Errorf("%q: the page names %q while sharing", c.cookies, named)
			}
		}
	}
}
