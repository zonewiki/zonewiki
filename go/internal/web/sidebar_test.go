package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

var (
	sidebarLineRE = regexp.MustCompile(`(?s)<a href="([^"]*)" class="module-link" data-module="(\w+)".*?<span class="module-label">([^<]*)</span>`)
	sidebarMenuRE = regexp.MustCompile(`<a href="([^"]*)" role="menuitem"`)
)

// The sidebar has a line for each module its reader has and for no other
// (sidebarOf): no space, count or place someone doesn't see is in it, none
// but the wiki for a public wiki's visitor, no space's name while sharing.
func TestTheSidebarHasItsReadersLines(t *testing.T) {
	t.Parallel()
	wk, do := brokenPastWeb(t)
	gitDoorSpaceFile(t, wk, "dev", "title = Moonlit quince\nmembers = bob:owns\n")
	wk.Store.Settings().Users["alice"].Role = people.RoleViewer
	wikitest.Set(t, &wk.Store.Cfg.Public, store.PublicView)
	for _, c := range []struct {
		who   string
		lines string // each line's label and where it goes
		menu  string // the spaces the line Spaces opens
		has   string // in the sidebar, and
		not   string // nowhere on the page (|: between two)
	}{
		{who: "bob", lines: "Notes /notes · Private /private · Wiki / · All your spaces /spaces · Tasks /tasks",
			menu: "/groups/dev /groups/zeta /spaces", has: `data-section="spaces" role="group" aria-label="Spaces"`, not: "nav-spaces-all"},
		{who: "alice", lines: "Wiki / · zeta /groups/zeta · Tasks /tasks", has: `data-section="spaces" role="group" aria-label="Spaces"`, not: "quince|/groups/dev|spaces-menu"},
		{who: "dana", lines: "Notes /notes · Private /private · Wiki / · Tasks /tasks", not: "quince|/groups/|data-section=\"private\"|spaces-menu"},
		{who: "bob, sharing", lines: "Notes /notes · Private /private · Wiki / · All your spaces /spaces · Tasks /tasks", not: "quince|/groups/|data-section=\"private\"|spaces-menu"},
		{who: "", lines: "Wiki /", not: `quince|/groups/|sidebar-heading|spaces-menu|nav-section|module-counts`},
	} {
		body := do(c.who, "GET", "/page/main/p", nil).Body.String()
		_, after, ok := strings.Cut(body, `<nav class="sidebar module-switch" aria-label="Zonewiki" id="the.sidebar">`)
		if !ok {
			t.Errorf("%q has no sidebar", c.who)
			continue
		}
		nav, after, _ := strings.Cut(after, "</nav>")
		var lines []string
		for _, m := range sidebarLineRE.FindAllStringSubmatch(nav, -1) {
			lines = append(lines, m[3]+" "+m[1])
		}
		if got := strings.Join(lines, " · "); got != c.lines {
			t.Errorf("%q: %s\nwant %s", c.who, got, c.lines)
		}
		if !strings.Contains(nav, c.has) {
			t.Errorf("%q: no %s in\n%s", c.who, c.has, nav)
		}
		for _, not := range strings.Split(c.not, "|") {
			if strings.Contains(body, not) {
				t.Errorf("%q: %s is on the page", c.who, not)
			}
		}
		// Updates, the user button and Sign in: whoever has one has it once, here.
		_, foot, _ := strings.Cut(nav, `data-module="wiki"`)
		for _, l := range []struct {
			class, in string
			has       bool
		}{
			{`class="top-updates"`, nav, c.who != "" && c.who != "bob, sharing"},
			{`class="top-user module-menu-btn"`, foot, c.who != ""},
			{`class="btn top-signin"`, foot, c.who == ""},
			{`class="zone-build"`, after, true},
		} {
			if want := map[bool]int{true: 1}[l.has]; strings.Count(l.in, l.class) != want || strings.Count(body, l.class) != want {
				t.Errorf("%q: %s is %d times in its place, %d on the page, want %d", c.who, l.class, strings.Count(l.in, l.class), strings.Count(body, l.class), want)
			}
		}
		menus, _, _ := strings.Cut(after, "<main")
		var items []string
		for _, m := range sidebarMenuRE.FindAllStringSubmatch(menus, -1) {
			items = append(items, m[1])
		}
		if got := strings.Join(items, " "); got != c.menu {
			t.Errorf("%q: the menu has %s, want %s", c.who, got, c.menu)
		}
	}
	if body := do("", "GET", "/login", nil).Body.String(); strings.Contains(body, "sidebar") || strings.Contains(body, "top-actions") || strings.Count(body, `class="zone-build"`) != 1 || strings.Contains(body, "skip-link") || !strings.Contains(body, `class="top-bar"`) {
		t.Error("the login page has a sidebar, or is not there")
	}
}

// A module's line has the name the strip hides as its tooltip, and says it
// is where the reader is; the wiki's leads home by the logo too.
func TestASidebarsLineSaysWhatItIs(t *testing.T) {
	t.Parallel()
	const app = "Zonewiki"
	for _, c := range []struct {
		line string
		data any
		want []string
		not  string // |: between two
	}{
		{"wiki_line", M{"line": wikiLine{}, "app": app}, []string{`title="Wiki"`, `aria-label="Wiki (Zonewiki home)"`}, "module-lock|aria-current"},
		{"wiki_line", M{"line": wikiLine{Title: "<Shed>", Current: true}, "app": app}, []string{`title="&lt;Shed&gt;"`, `aria-current="page"`, `<span class="module-label">&lt;Shed&gt;</span>`}, "module-lock"},
		{"spaces_line", spacesLine{Name: "dev", Tip: "dev: who"}, []string{`title="dev: who"`, iconSign("people", "Shared"), `>dev</span>`}, "module-lock|aria-current"},
		{"spaces_line", spacesLine{Current: true, Elsewhere: true, Name: "dev"}, []string{`title="Spaces"`, `>dev</span>`}, "module-lock|aria-current"},
		{"spaces_line", spacesLine{Current: true, Lines: []placeLine{{Current: true}}}, []string{`aria-current="true"`, `>All your spaces</span>`}, "module-lock"},
		{"spaces_line", spacesLine{}, []string{`>All your spaces</span>`}, "module-lock|aria-current"},
		{"private_line", privateLine{Current: true, Lines: []placeLine{{}}}, []string{`title="Private: only you see it"`, `aria-current="page"`, `<span class="module-lock">`}, ""},
		{"notes_line", notesLine{}, []string{`title="Notes"`}, "module-lock|aria-current"},
		{"notes_line", notesLine{Own: true}, []string{`title="Notes: only you see it"`, `<span class="module-lock">` + iconSign("private", "Private")}, "aria-current"},
		{"tasks_line", tasksLine{Current: true, First: TaskPlace{Href: "/a", Counts: wiki.TaskCounts{Title: "Tasks: 5"}}, Last: &TaskPlace{Href: "/b"}}, []string{`href="/b"`, `title="Tasks: 5"`, `aria-current="page"`}, "module-lock"},
	} {
		got := signsDrawn(t, c.line, c.data)
		for _, want := range c.want {
			if !strings.Contains(got, want) {
				t.Errorf("%s: no %s in\n%s", c.line, want, got)
			}
		}
		for _, not := range strings.Split(c.not, "|") {
			if not != "" && strings.Contains(got, not) {
				t.Errorf("%s: %s in\n%s", c.line, not, got)
			}
		}
	}
}

// Each view asks for the sidebar once, in page: a reading of every
// space's members and the tasks' counts. The test reads the source, where
// one call is written; it would not see a view that runs page twice.
func TestAViewAsksForItsSidebarOnce(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		text, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		calls = append(calls, slices.Repeat([]string{f}, strings.Count(string(text), ".sidebarOf("))...)
	}
	if !slices.Equal(calls, []string{"views.go"}) {
		t.Errorf("sidebarOf is called in %v", calls)
	}
}

// 🌐 is by the logo where remote access is on, and not in the top bar too; a
// page before a login has it there.
func TestTheSidebarSaysThatRemoteAccessIsOn(t *testing.T) {
	t.Parallel()
	wk, do := brokenPastWeb(t)
	for _, on := range []bool{false, true} {
		wikitest.Set(t, &wk.Store.Cfg.AllowRemote, on)
		want := map[bool]int{true: 1}[on]
		page := do("bob", "GET", "/page/main/p", nil).Body.String()
		top, _, _ := strings.Cut(page, `class="top-search"`)
		if strings.Count(top, `class="remote-badge"`) != want || strings.Count(page, `class="remote-badge"`) != want {
			t.Errorf("remote access %v: not %d by the logo alone", on, want)
		}
		if n := strings.Count(do("", "GET", "/welcome/none", nil).Body.String(), `class="remote-badge"`); n != want {
			t.Errorf("remote access %v: %d on a page before a login", on, n)
		}
	}
}

// A browser whose sidebar is collapsed (zone-nav at 1, by its scheme's name
// alone) gets every page with the class the stylesheet makes a strip of,
// beside sharing mode's; nothing else in the cookie does, and none of it is
// on the page. A page before a login has no sidebar to collapse.
func TestACollapsedSidebarIsDrawnFromItsCookie(t *testing.T) {
	t.Parallel()
	wk, _ := brokenPastWeb(t)
	bob := gateSession(t, wk, "bob")
	h := web(wk).NewHandler()
	for _, c := range []struct {
		https       bool
		cookies     string
		path, class string
	}{
		{false, "zone-nav=1", "/page/main/p", ` class="nav-collapsed"`},
		{false, "zone-nav=1; zone-sharing=1", "/page/main/p", ` class="sharing nav-collapsed"`},
		{false, "zone-sharing=1", "/page/main/p", ` class="sharing"`},
		{false, "zone-nav=1", "/edit/main/p", ` class="nav-collapsed"`},
		{false, "zone-nav=1", "/login", ""},
		{false, "zone-nav=planted1", "/page/main/p", ""},
		{false, "zone-nav=", "/page/main/p", ""},
		{false, "__Host-zone-nav=1", "/page/main/p", ""},
		{true, "__Host-zone-nav=1", "/page/main/p", ` class="nav-collapsed"`},
		{true, "zone-nav=1", "/page/main/p", ""},
	} {
		r := httptest.NewRequest("GET", c.path, nil)
		r.Host = "localhost:5000"
		if c.https {
			r.Header.Set("X-Forwarded-Proto", "https")
		}
		r.Header.Set("Cookie", c.cookies)
		if c.path != "/login" {
			session := *bob
			session.Name = sessionCookieName(r)
			r.AddCookie(&session)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		tag := regexp.MustCompile(`<html[^>]*>`).FindString(w.Body.String())
		class := regexp.MustCompile(` class="[^"]*"`).FindString(tag)
		if w.Code != http.StatusOK || class != c.class {
			t.Errorf("https %v, %q, %s: status %d, %s, want%s", c.https, c.cookies, c.path, w.Code, tag, c.class)
		}
		if named := strings.Contains(tag, "data-nav-cookie="); named != (c.path != "/login") {
			t.Errorf("%s names the cookie: %v", c.path, named)
		}
		if strings.Contains(w.Body.String(), "planted") {
			t.Errorf("%q is on the page", c.cookies)
		}
	}
}

// The sidebar's lines in their sections: private spaces have one of their own
// once there are several, whoever isn't in the main space has none of its
// line, and a section without a line is none. A visitor has lines alone.
func TestTheSidebarsSections(t *testing.T) {
	t.Parallel()
	one, several := &privateLine{}, &privateLine{Lines: []placeLine{{}}}
	first := &tasksLine{First: TaskPlace{Href: "/tasks"}}
	drawn := regexp.MustCompile(`class="module-link" data-module="(\w+)"|<div class="nav-section( folded)?" data-section="(\w+)"`)
	for _, c := range []struct {
		sb   sidebar
		want string
	}{
		{sidebar{Wiki: &wikiLine{}, Private: one, Tasks: first, Notes: &notesLine{}, Account: true}, "notes private | spaces: wiki | tasks: tasks"},
		{sidebar{Wiki: &wikiLine{}, Spaces: &spacesLine{}, Private: several, Tasks: first, Notes: &notesLine{}, Account: true, Folded: foldedSections{Private: true, Tasks: true}},
			"notes | private-: private | spaces: wiki spaces | tasks-: tasks"},
		{sidebar{Private: one, Tasks: first, Notes: &notesLine{}, Account: true, Folded: foldedSections{Spaces: true}}, "notes private | tasks: tasks"},
		{sidebar{Wiki: &wikiLine{}, Tasks: first, Account: true}, "| spaces: wiki | tasks: tasks"},
		{sidebar{Wiki: &wikiLine{}}, "wiki"},
	} {
		var got []string
		for _, m := range drawn.FindAllStringSubmatch(signsDrawn(t, "sidebar", view{&pageShell{Sidebar: &c.sb}}), -1) {
			switch {
			case m[1] != "":
				got = append(got, m[1])
			case m[3] != "":
				got = append(got, "|", m[3]+map[bool]string{true: "-"}[m[2] != ""]+":")
			}
		}
		if got := strings.Join(got, " "); got != c.want {
			t.Errorf("%s\nwant %s", got, c.want)
		}
	}
}

// A section this browser folded (zone-nav-folded, by its scheme's name) is
// drawn folded, its heading saying so; nothing else of the cookie counts or
// is on the page.
func TestAFoldedSectionIsDrawnFromItsCookie(t *testing.T) {
	t.Parallel()
	wk, _ := brokenPastWeb(t)
	bob := gateSession(t, wk, "bob")
	h := web(wk).NewHandler()
	for _, c := range []struct{ cookies, want string }{
		{"", "spaces true tasks true"},
		{"zone-nav-folded=tasks", "spaces true tasks- false"},
		{"zone-nav-folded=private.tasks.spaces", "spaces- false tasks- false"},
		{"zone-nav-folded=planted.spaces.", "spaces- false tasks true"},
		{"__Host-zone-nav-folded=tasks", "spaces true tasks true"},
	} {
		w := gatesDo(t, h, "GET", "localhost:5000", "/page/main/p", http.Header{"Cookie": {bob.String() + "; " + c.cookies}}, nil)
		var got []string
		for _, m := range regexp.MustCompile(`<div class="nav-section( folded)?" data-section="(\w+)"[^>]*>\s*<button [^>]*aria-expanded="(\w+)"`).FindAllStringSubmatch(w.Body.String(), -1) {
			got = append(got, m[2]+map[bool]string{true: "-"}[m[1] != ""]+" "+m[3])
		}
		if strings.Join(got, " ") != c.want || strings.Contains(w.Body.String(), "planted") {
			t.Errorf("%q: %v, want %s", c.cookies, got, c.want)
		}
	}
}

// aroundThePage: the sidebar, the menus it opens and the phone's bar of a page.
func aroundThePage(body string) string {
	_, side, _ := strings.Cut(body, `id="the.sidebar"`)
	side, rest, _ := strings.Cut(side, "<main")
	_, bar, _ := strings.Cut(rest, `<nav class="action-buttons"`)
	return side + bar
}

// Sharing mode names no private space, no made one and no list of theirs, and
// not the main space's title, in any line, tab or menu: each kind of line has a
// row here, drawn with its names first, then while sharing, where it is the
// plain line and no row's name is around the page.
func TestSharingModeNamesNothingInAnyLine(t *testing.T) {
	t.Parallel()
	wk, get := spaceLines(t)
	gitDoorSpaceFile(t, wk, "main", "title = Shed\nmembers = everyone:writes, alice:owns\n")
	gitDoorSpaceFile(t, wk, "fir", "title = Walnut\nmembers = alice:owns, carol:owns\n")
	get("alice", "/page/main/index", "") // the files taken up
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		for _, l := range []struct {
			name, space string
			private     bool
		}{{"herbs", "", false}, {"hushed", "", false}, {"diary", "", true}, {"plum", "fir", false}} {
			if _, err := wk.Tasks.CreateListOp(ph, access.AsUser("alice"), l.name, l.private, false, l.space, ""); err != nil {
				t.Fatal(l.name, err)
			}
		}
	})
	listTabsViewSet(t, wk, taskmodel.SharedOwner(), "hushed", "", map[string]string{"noshare": "1"})
	const tasks, own = "/tasks?list=mine · Tasks · Tasks", "/page/main/index"
	rows := []struct {
		kind               string // the field of sidebar
		who, path, cookies string
		names              string // what it says out of sharing mode (|: between two)
		plain              string // while sharing: where it goes, its tooltip and its label
	}{
		{"Wiki", "alice", own, "", ">Shed<", "/ · Wiki · Wiki"},
		{"Spaces", "carol", own, "", ">Walnut<|/groups/fir", "/spaces · Your spaces · All your spaces"},
		{"Spaces", "alice", "/page/fir/index", "zone-recent-spaces=fir.elm", ">Walnut<|/groups/fir|/groups/elm|Apple tree|All your spaces</a>", "/spaces · Your spaces · All your spaces"},
		{"Private", "alice", "/page/~/alice/p6/index", "", "Journal p6|Journal p1|nav-space|spaces-menu|All private spaces", "/private · Private: only you see it · Private"},
		{"Tasks", "alice", own, "zone-tasks-place=list%3Aprivate%2Fdiary", "diary", tasks},
		{"Tasks", "alice", own, "zone-tasks-place=list%3Afir%2Fplum", "plum|list=fir|Walnut / ", tasks},
		{"Tasks", "alice", own, "zone-tasks-place=list%3Ahushed", "hushed", tasks},
		{"Tasks", "alice", own, "zone-tasks-place=list%3Aherbs", "", "/tasks?list=herbs · Tasks · Tasks"},
		{"Notes", "alice", "/notes", "", "", "/notes · Notes: only you see it · Notes"},
	}
	kinds, names := map[string]bool{}, []string{}
	for _, c := range rows {
		kinds[c.kind] = true
		if c.names != "" {
			names = append(names, strings.Split(c.names, "|")...)
		}
	}
	for _, f := range reflect.VisibleFields(reflect.TypeFor[sidebar]()) {
		noLine := f.Type.Kind() == reflect.Bool || f.Type == reflect.TypeFor[foldedSections]()
		if !noLine && !kinds[f.Name] {
			t.Errorf("the line %s has no row: what does it say while sharing?", f.Name)
		}
	}
	line := regexp.MustCompile(`(?s)<a href="([^"]*)" class="module-link" data-module="(\w+)" title="([^"]*)".*?<span class="module-label">([^<]*)</span>`)
	for _, c := range rows {
		body, _ := get(c.who, c.path, c.cookies)
		if c.names != "" {
			for _, name := range strings.Split(c.names, "|") {
				if !strings.Contains(aroundThePage(body), name) {
					t.Errorf("%s, %s at %s: %q isn't said out of sharing mode, so the row tells nothing", c.kind, c.who, c.path, name)
				}
			}
		}
		body, _ = get(c.who, c.path, c.cookies+"; zone-sharing=1")
		around, got := aroundThePage(body), ""
		for _, name := range names {
			if strings.Contains(around, name) {
				t.Errorf("%s, %s at %s, %q: %q is around the page while sharing", c.kind, c.who, c.path, c.cookies, name)
			}
		}
		for _, m := range line.FindAllStringSubmatch(around, -1) {
			if m[2] == strings.ToLower(c.kind) {
				got += m[1] + " · " + m[3] + " · " + m[4]
			}
		}
		if got != c.plain {
			t.Errorf("%s, %s at %s, %q: the line is %q while sharing, want %q", c.kind, c.who, c.path, c.cookies, got, c.plain)
		}
	}
}
