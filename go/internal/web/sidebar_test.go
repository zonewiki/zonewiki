package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki/wikitest"
)

var (
	sidebarLineRE = regexp.MustCompile(`(?s)<a href="([^"]*)" class="module-link" data-module="(\w+)".*?<span class="module-label">([^<]*)</span>`)
	sidebarMenuRE = regexp.MustCompile(`<a href="([^"]*)" role="menuitem"`)
)

// The sidebar has a line for each module its reader has and for no other
// (moduleLinks): no space, count or place someone doesn't see is in it, none
// but the wiki for a public wiki's visitor, no space's name while sharing.
func TestTheSidebarHasItsReadersLines(t *testing.T) {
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
		{who: "bob", lines: "Wiki / · Tasks /tasks · Notes /notes · All your spaces /spaces · Private /private",
			menu: "/groups/dev /groups/zeta /spaces", has: `<div class="sidebar-heading">Spaces</div>`, not: "nav-spaces-all"},
		{who: "alice", lines: "Wiki / · Tasks /tasks · zeta /groups/zeta", has: `<div class="sidebar-heading">Spaces</div>`, not: "quince|/groups/dev|spaces-menu"},
		{who: "dana", lines: "Wiki / · Tasks /tasks · Notes /notes · Private /private", not: "quince|/groups/|sidebar-heading|spaces-menu"},
		{who: "bob, sharing", lines: "Wiki / · Tasks /tasks · Notes /notes · Spaces /spaces · Private /private", not: "quince|/groups/|sidebar-heading|spaces-menu"},
		{who: "", lines: "Wiki /", not: `quince|/groups/|sidebar-heading|spaces-menu|sidebar-places|module-counts`},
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
	const app = "Zonewiki"
	for _, c := range []struct {
		link moduleLink
		want []string
	}{
		{moduleLink{Key: "wiki", Label: "Wiki"}, []string{`title="Wiki"`, `aria-label="Wiki (Zonewiki home)"`}},
		{moduleLink{Key: "wiki", Label: "Wiki", Name: "<Shed>", Tip: "<Shed>", Current: true}, []string{`title="&lt;Shed&gt;"`, `aria-current="page"`, `<span class="module-label">&lt;Shed&gt;</span>`}},
		{moduleLink{Key: "spaces", Label: "Spaces", Name: "dev", Tip: "dev: who"}, []string{`title="dev: who"`, iconSign("people", "Shared"), `>dev</span>`}},
		{moduleLink{Key: "spaces", Label: "Spaces", Current: true, NotHere: true, Name: "dev"}, []string{`>dev</span>`}},
		{moduleLink{Key: "spaces", Label: "Spaces", Current: true, Lines: []placeLine{{Current: true}}}, []string{`aria-current="true"`, `>All your spaces</span>`}},
		{moduleLink{Key: "notes", Label: "Notes"}, []string{`title="Notes"`}},
		{moduleLink{Key: "notes", Label: "Notes", Own: true}, []string{`title="Notes: only you see it"`, `<span class="module-lock">` + iconSign("private", "Private")}},
	} {
		got := signsDrawn(t, "nav_item", M{"link": c.link, "app": app})
		for _, want := range c.want {
			if !strings.Contains(got, want) {
				t.Errorf("no %s in\n%s", want, got)
			}
		}
		if !c.link.Own && strings.Contains(got, "module-lock") || (!c.link.Current || c.link.NotHere) && strings.Contains(got, "aria-current") {
			t.Errorf("a lock, or current:\n%s", got)
		}
	}
}

// Each view asks for the module links once, in page: a reading of every
// space's members and the tasks' counts. The test reads the source, where
// one call is written; it would not see a view that runs page twice.
func TestAViewAsksForItsModuleLinksOnce(t *testing.T) {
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
		calls = append(calls, slices.Repeat([]string{f}, strings.Count(string(text), ".moduleLinks("))...)
	}
	if !slices.Equal(calls, []string{"views.go"}) {
		t.Errorf("moduleLinks is called in %v", calls)
	}
}

// 🌐 is by the logo where remote access is on, and not in the top bar too; a
// page before a login has it there.
func TestTheSidebarSaysThatRemoteAccessIsOn(t *testing.T) {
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
