package web

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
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
	return strings.Join(names, " · "), ok && strings.Count(line, "</a>") == 1 && strings.Count(body, `class="lists-rail"`) == 1 && strings.Count(under, `class="lists-rail"`) == 1
}

var listRowRE = regexp.MustCompile(`data-row="list:[^"]*"><a href="[^"]*" role="menuitem"( aria-current="page")?><span>([^<]*)</span>.*?</a>(?:<button [^>]*aria-checked="(true|false)")?`)

// listRows: the rows of More lists on body, a pinned one's with a ^, one
// without a pin to press with a -, the view's in brackets; "" where there is
// no ⋯ for it under Tasks.
func listRows(body string) string {
	if !strings.Contains(body, `<a href="/tasks" class="nav-more" data-of="more-lists" aria-label="More lists" title="More lists"><svg`) {
		return strings.Repeat("rows without a ⋯", strings.Count(body, `data-row="list:`))
	}
	var rows []string
	for _, m := range listRowRE.FindAllStringSubmatch(body, -1) {
		name := m[2] + map[string]string{"true": "^", "": "-"}[m[3]]
		if m[1] != "" {
			name = "[" + name + "]"
		}
		rows = append(rows, name)
	}
	return strings.Join(rows, " · ")
}

// taskPlaceCookie: the cookie of the view of the tasks shown last.
func taskPlaceCookie(key string) string { return "zone-tasks-place=" + url.QueryEscape(key) }

// Every view has the lists the Tasks page has, in the sidebar under Tasks:
// those the reader sees (alice reads and writes nothing, dana is in no space),
// no other's private one, the same while sharing but for the Inbox, an
// archived space's too. With a pin the pinned ones, with their counts, and the
// one on screen; without, all. The menu has every list, pins to press and
// lines to drag for who may pin. The Tasks link goes back to the view last shown.
func TestTheSidebarHasTheTaskListsOnEveryView(t *testing.T) {
	t.Parallel()
	wk, _ := brokenPastWeb(t)
	h := web(wk).NewHandler()
	link := regexp.MustCompile(`<a href="([^"]*)" class="module-link" data-module="tasks"`)
	check := func(who, target, cookies, want, rows, back string) {
		t.Helper()
		who, sharing := strings.CutSuffix(who, ", sharing")
		if sharing {
			cookies += "; zone-sharing=1"
		}
		body := html.UnescapeString(gatesDo(t, h, "GET", "localhost:5000", target, http.Header{"Cookie": {gateSession(t, wk, who).String() + "; " + cookies}}, nil).Body.String())
		if got, ok := sidebarLists(body); got != want || !ok {
			t.Errorf("%q, %s: %v %s\nwant %s", who, target, ok, got, want)
		}
		if got := listRows(body); got != rows {
			t.Errorf("%q, %s: More lists has %s\nwant %s", who, target, got, rows)
		}
		if got := strings.Contains(body, `<div class="lists-rail" data-reorder>`); got != (who != "alice" && !sharing) {
			t.Errorf("%q, %s: pins to drag: %v", who, target, got)
		}
		if m := link.FindStringSubmatch(body); m == nil || m[1] != back {
			t.Errorf("%q, %s, %q: the Tasks link is %q, want %s", who, target, cookies, m, back)
		}
		_, rail, _ := strings.Cut(body, `<div class="lists-rail"`)
		rail, _, _ = strings.Cut(rail, `class="nav-more"`)
		for _, line := range strings.SplitAfter(rail, "</a>") {
			place := strings.Contains(line, "lists-rail-place")
			first := strings.Contains(line, "lists-rail-all") && !strings.Contains(rail, `data-place="mine"`)
			if strings.Contains(line, `class="module-counts"`) != (place || first) {
				t.Errorf("%q, %s: the counts of %s", who, target, line)
			}
		}
	}
	check("bob", "/tasks", "", "[All tasks]", "", "/tasks")
	check("bob", "/notes", "", "All tasks", "", "/tasks")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		for _, l := range []struct {
			name, group  string
			private, pin bool
		}{{"team", "", false, true}, {"hush", "", false, false}, {"diary", "", true, false}, {"plum", "dev", false, false}, {"seeds", "zeta", false, true}} {
			if _, err := wk.Tasks.CreateListOp(ph, access.AsUser("bob"), l.name, l.private, l.pin, l.group, ""); err != nil {
				t.Fatal(l.name, err)
			}
		}
	})
	wk.Store.Settings().Users["alice"].Role = people.RoleViewer
	wikitest.Set(t, &wk.Store.Cfg.Public, store.PublicView)
	const pinned = "My tasks · Inbox* · All tasks · team · zeta / seeds+"
	check("bob", "/tasks?list=team", "", "My tasks · Inbox* · All tasks · [team] · zeta / seeds+", "hush · [team^] · dev / plum · Private / diary · zeta / seeds^", "/tasks?list=team")
	check("bob", "/tasks?list=hush", "", pinned+" · [hush]", "[hush] · team^ · dev / plum · Private / diary · zeta / seeds^", "/tasks?list=hush")
	check("bob, sharing", "/tasks", "", "My tasks · [All tasks] · team · zeta / seeds+", "hush- · team- · dev / plum- · Private / diary- · zeta / seeds-", "/tasks")
	check("alice", "/tasks", "", "[All tasks] · hush · team · zeta / seeds+", "hush- · team- · zeta / seeds-", "/tasks")
	check("dana", "/tasks?list=mine", "", "[My tasks] · Inbox* · All tasks · hush · team", "hush · team", "/tasks?list=mine")
	for _, target := range []string{"/page/main/p", "/edit/main/p", "/changes", "/updates", "/notes", "/spaces", "/search"} {
		check("bob", target, "", pinned, "hush · team^ · dev / plum · Private / diary · zeta / seeds^", "/tasks?list=mine")
	}
	check("alice", "/page/main/p", taskPlaceCookie("list:hush"), "All tasks · hush · team · zeta / seeds+", "hush- · team- · zeta / seeds-", "/tasks?list=hush")
	check("dana", "/page/main/p", taskPlaceCookie("list:dev/plum"), "My tasks · Inbox* · All tasks · hush · team", "hush · team", "/tasks?list=mine")
	for key, back := range map[string]string{"mine": "/tasks?list=mine", "all": "/tasks", "inbox": "/tasks?list=inbox", "list:team": "/tasks?list=team", "list:nope": "/tasks?list=mine",
		"list:private/diary": "/tasks?list=private/diary", "list:dev/plum": "/tasks?list=dev/plum"} {
		check("bob", "/page/main/p", taskPlaceCookie(key), pinned, "hush · team^ · dev / plum · Private / diary · zeta / seeds^", back)
	}
	gitDoorSpaceFile(t, wk, "dev", "title = Moonlit quince\narchived = yes\nmembers = bob:owns\n")
	check("bob", "/tasks?list=dev/plum", "", pinned+" · [Moonlit quince / plum+]", "hush · team^ · [Moonlit quince / plum] · Private / diary · zeta / seeds^", "/tasks?list=dev/plum")
	if body := gatesDo(t, h, "GET", "localhost:5000", "/tasks", nil, nil).Body.String(); strings.Contains(body, "lists-rail") || strings.Contains(body, "team") {
		t.Error("a visitor reads the lists")
	}
}

// Which spaces and lists have a line is one rule: with a pin in either half the
// pinned ones and the one on screen; without, all of ten, above that five of
// each half, the one on screen among them, then the ones opened last.
func TestASectionsLinesFollowOneRule(t *testing.T) {
	t.Parallel()
	ten := strings.Fields("a b c d e f g h i j")
	eleven := append(slices.Clone(ten), "k")
	for _, c := range []struct {
		halves []named
		want   string
	}{
		{[]named{{names: ten, here: "j"}}, "a b c d e f g h i j"},
		{[]named{{names: eleven}}, "a b c d e"},
		{[]named{{names: eleven, here: "k", recent: []string{"j", "nope"}}}, "a b c j k"},
		{[]named{{names: eleven, here: "k", pins: []string{"c", "b"}, recent: []string{"j"}}}, "b c k"},
		{[]named{{names: ten[:2]}, {names: ten, here: "j"}}, "a b | a b c d j"},
		{[]named{{names: ten[:2], here: "b"}, {names: ten, pins: []string{"d"}}}, "b | d"},
		{[]named{{}}, ""},
	} {
		var got []string
		for _, half := range withLines(c.halves...) {
			got = append(got, strings.Join(half, " "))
		}
		if got := strings.Join(got, " | "); got != c.want {
			t.Errorf("%+v: %s, want %s", c.halves, got, c.want)
		}
	}
}

// A pin made in the menu answers with the lines, the menu and, on the Tasks
// page, the row and the ⋯ menu's Pin as that view has them from then on, and
// leaves the view last shown; one made already changes nothing. A list that
// isn't there or not theirs is one answer. While some lists can't be read the
// pin is kept and that is said, not lines without them.
func TestPinningAListAnswersWithItsLines(t *testing.T) {
	t.Parallel()
	wk, do := brokenPastWeb(t)
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		for _, l := range [][2]string{{"team", ""}, {"hush", ""}, {"plum", "dev"}} {
			if _, err := wk.Tasks.CreateListOp(ph, access.AsUser("bob"), l[0], false, false, l[1], ""); err != nil {
				t.Fatal(err)
			}
		}
	})
	pin := func(who, list, pin, at, place string) *httptest.ResponseRecorder {
		return do(who, "POST", "/tasks/pin-list", url.Values{"list": {list}, "pin": {pin}, "drawn": {"1"}, "at": {at}, "place": {place}})
	}
	part := func(body, from, to string) string {
		_, after, ok := strings.Cut(body, from)
		inside, _, end := strings.Cut(after, to)
		return map[bool]string{true: inside}[ok && end]
	}
	for _, c := range []struct{ list, pin, page, at, place, pins string }{
		{"hush", "1", "/page/main/p", "/page/main/p", "", "hush"},
		{"dev/plum", "1", "/tasks?list=team", "/tasks", "list:team", "hush dev/plum"},
		{"dev/plum", "1", "/tasks?list=dev/plum", "/tasks", "list:dev/plum", "hush dev/plum"},
		{"hush", "0", "/tasks", "/tasks", "all", "dev/plum"},
		{"dev/plum", "0", "/notes", "/notes", "list:nope", ""},
	} {
		w := pin("bob", c.list, c.pin, c.at, c.place)
		if w.Code != 200 || len(w.Result().Cookies()) > 0 {
			t.Fatalf("%+v: %d, %v", c, w.Code, w.Result().Cookies())
		}
		var pins []string
		for _, l := range wk.Tasks.PinnedLists(access.AsUser("bob"), wk.Tasks.TaskLists(access.AsUser("bob"))) {
			pins = append(pins, l.Ref)
		}
		if got := strings.Join(pins, " "); got != c.pins {
			t.Errorf("%+v: the pins are %s", c, got)
		}
		page, onTasks := do("bob", "GET", c.page, nil).Body.String(), c.at == "/tasks"
		for _, p := range []struct {
			from, to string
			there    bool
		}{
			{`<div class="lists-rail"`, "\n</div>", true}, {`data-module="more-lists" role="menu"`, "</div>", true},
			{`<nav class="tasks-places"`, "</nav>", onTasks}, {`action="/tasks/pin-list"`, "</form>", onTasks && c.place != "all"},
		} {
			drawn, there := part(w.Body.String(), p.from, p.to), part(page, p.from, p.to)
			if drawn != there || (drawn != "") != p.there {
				t.Errorf("%+v: %s is drawn\n%s\non the page\n%s", c, p.from, drawn, there)
			}
		}
	}
	for _, list := range []string{"nope", "dev/plum", "dev/nope"} {
		if w := pin("dana", list, "1", "/notes", ""); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), pinNoList) {
			t.Errorf("dana's pin of %s: %d %s", list, w.Code, w.Body)
		}
	}
	wikitest.TasksUnread(t, wk, "dev", "lists.json")
	if w := pin("bob", "team", "1", "/notes", ""); w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), pinUndrawn) {
		t.Errorf("with lists unread: %d %s", w.Code, w.Body)
	}
}
