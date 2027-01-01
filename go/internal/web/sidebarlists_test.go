package web

import (
	"cmp"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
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
// stand in the sidebar, right under Lists.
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

var (
	listRowRE  = regexp.MustCompile(`data-row="(?:list:[^"]*|all)"(?: data-fixed)?><label title="([^"]*)"><input type="checkbox"( checked)?`)
	listLeftRE = regexp.MustCompile(`role="menuitem" data-place="(?:list:[^"]*|all)"(?: aria-current="page")?><span>([^<]*)</span>`)
	listMoreRE = regexp.MustCompile(`<a href="/tasks" class="nav-dots" data-of="more-lists"(?: data-left)? aria-label="Lists: (?:(\d+) )?more" title="(?:(\d+) more lists?|Edit)"( hidden)?>`)
)

// listRows: the rows of the lists' edit mode on body, a ticked one's with a ^,
// then after a | those the ⋯'s menu has, whose number is there only with some,
// as Edit is with a row.
func listRows(body string) string {
	var rows, left []string
	for _, m := range listRowRE.FindAllStringSubmatch(body, -1) {
		rows = append(rows, m[1]+map[bool]string{true: "^"}[m[2] != ""])
	}
	for _, m := range listLeftRE.FindAllStringSubmatch(body, -1) {
		left = append(left, m[1])
	}
	n := map[bool]string{true: strconv.Itoa(len(left))}[len(left) > 0]
	if m := listMoreRE.FindStringSubmatch(body); m == nil || m[1] != n || m[2] != n || (m[3] != "") != (len(left)+len(rows) == 0) {
		return "a ⋯ that isn't " + n + " more"
	}
	if edit := strings.Contains(body, `data-of="lists" role="menuitem">Edit<`); edit != (len(rows) > 0) {
		return "Edit without rows, or rows without it"
	}
	return strings.Join(rows, " · ") + " | " + strings.Join(left, " · ")
}

var (
	switchRowRE = regexp.MustCompile(`(?s)<a href="([^"]*)" role="menuitem" data-place="([^"]*)"( class="has-line")?( aria-current="page")?><span>([^<]*)</span>(.*?)</a>`)
	switcherRE  = regexp.MustCompile(`(?s)<a href="([^"]*)" class="(?:tasks-place |lists-more-item)[^"]*"([^>]*)>(.*?)</a>`)
)

// switcher: what of a link of the Tasks page's row (a pill, More's) or of the
// strip's menu both have: where to, whether it is the current one, whose it is, its counts.
func switcher(href, attrs, inside string) string {
	marks := strings.Count(inside, "<svg")
	_, counts, _ := strings.Cut(inside, `<span class="module-counts">`)
	return strings.Join([]string{href, strconv.FormatBool(strings.Contains(attrs, "aria-current")), strconv.Itoa(marks), counts}, " ")
}

// checkSwitch: the menu of the strip's Tasks icon on body, a view: with the
// views, the pins, the other lists and All tasks, those of the sidebar's lines
// marked as such; on the Tasks page exactly what the row and More have, the
// pills in their order.
func checkSwitch(t *testing.T, what, body string) {
	t.Helper()
	_, menu, _ := strings.Cut(body, `data-module="more-lists" role="menu"`)
	menu, _, _ = strings.Cut(menu, "</div></div>")
	var rows, lined, row []string // lined: an unpinned one on screen has a line too, and no class
	for _, m := range switchRowRE.FindAllStringSubmatch(menu, -1) {
		rows = append(rows, switcher(m[1], m[4], m[6]))
		if m[3] != "" || m[4] != "" {
			lined = append(lined, m[5])
		}
	}
	_, rail, _ := strings.Cut(body, `<div class="lists-rail">`)
	rail, _, _ = strings.Cut(rail, "\n</div>")
	var lines []string
	for _, m := range sidebarListRE.FindAllStringSubmatch(rail, -1) {
		lines = append(lines, m[5])
	}
	if slices.Sort(lines); len(rows) > 0 {
		if slices.Sort(lined); !slices.Equal(lines, lined) {
			t.Errorf("%s: the strip's menu marks as lines %q, the sidebar has %q", what, lined, lines)
		}
	}
	_, nav, onTasks := strings.Cut(body, `<nav class="tasks-places"`)
	if !onTasks {
		return
	}
	nav, _, _ = strings.Cut(nav, "</nav>")
	pills := 0
	for _, m := range switcherRE.FindAllStringSubmatch(nav, -1) {
		row = append(row, switcher(m[1], m[2], m[3]))
		if strings.Contains(m[0], `class="tasks-place `) {
			pills++
		}
	}
	ends := func(all []string) (string, string) { return strings.Join(all[:pills], "\n"), all[len(all)-1] }
	if len(rows) != len(row) {
		t.Fatalf("%s: the strip's menu has\n%s\nthe row\n%s", what, strings.Join(rows, "\n"), strings.Join(row, "\n"))
	}
	first, last := ends(rows)
	rowFirst, rowLast := ends(row)
	// All tasks has the counts where it is first of the lines; the row's has none.
	if last, _, _ = strings.Cut(last, "<span"); first != rowFirst || strings.TrimSpace(last) != strings.TrimSpace(rowLast) {
		t.Errorf("%s: the strip's menu has\n%s\n%s\nthe row\n%s\n%s", what, first, last, rowFirst, rowLast)
	}
	slices.Sort(rows[pills : len(rows)-1])
	slices.Sort(row[pills : len(row)-1])
	if !slices.Equal(rows[pills:len(rows)-1], row[pills:len(row)-1]) {
		t.Errorf("%s: of the lists not pinned the strip's menu has\n%q\nMore\n%q", what, rows[pills:], row[pills:])
	}
}

// taskPlaceCookie: the cookie of the view of the tasks shown last.
func taskPlaceCookie(key string) string { return "zone-tasks-place=" + url.QueryEscape(key) }

// Every view has the lists the Tasks page has, in the sidebar under Lists:
// those the reader sees (alice reads and writes nothing, dana is in no space),
// no other's private one, the same while sharing but for the Inbox, an
// archived space's too. Once chosen, be it none, the pinned ones, with their
// counts, and the one on screen; before, all, and so for who has no pin and may
// not pin (a viewer, anyone sharing). The ⋯'s menu has those not pinned, the one on
// screen too, edit mode the pinned ones, for who may pin. The strip's menu has what the Tasks page's row has
// (checkSwitch), none without a list. The Tasks link goes back to the view last shown.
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
			t.Errorf("%q, %s: the rows are %s\nwant %s", who, target, got, rows)
		}
		checkSwitch(t, who+", "+target, body)
		if none := !strings.Contains(body, `role="menuitem" data-place="all"`); none != (strings.Trim(want, "[]") == "All tasks") {
			t.Errorf("%q, %s: the strip's menu has nothing: %v", who, target, none)
		}
		if m := link.FindStringSubmatch(body); m == nil || m[1] != back {
			t.Errorf("%q, %s, %q: the Tasks link is %q, want %s", who, target, cookies, m, back)
		}
		_, rail, _ := strings.Cut(body, `<div class="lists-rail"`)
		rail, _, _ = strings.Cut(rail, "\n</div>")
		for _, line := range strings.SplitAfter(rail, "</a>") {
			place := strings.Contains(line, "lists-rail-place")
			first := strings.Contains(line, "lists-rail-all") && !strings.Contains(rail, `data-place="mine"`)
			if strings.Contains(line, `class="module-counts"`) != (place || first) {
				t.Errorf("%q, %s: the counts of %s", who, target, line)
			}
		}
	}
	check("bob", "/tasks", "", "[All tasks]", " | ", "/tasks")
	check("bob", "/notes", "", "All tasks", " | ", "/tasks")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		for _, l := range []struct {
			name, group  string
			private, pin bool
		}{{"team", "", false, true}, {"hush", "", false, false}, {"diary", "", true, false}, {"plum", "dev", false, false}, {"seeds", "zeta", false, true}} {
			if _, err := wk.Tasks.CreateListOp(ph, access.AsUser("bob"), l.name, l.private, l.pin, l.group, "", nil); err != nil {
				t.Fatal(l.name, err)
			}
		}
	})
	wk.Store.Settings().Users["alice"].Role = people.RoleViewer
	wikitest.Set(t, &wk.Store.Cfg.Public, store.PublicView)
	const pinned = "My tasks · Inbox* · All tasks · team · zeta / seeds+"
	const edit, left = "All tasks^ · team^ · zeta / seeds^ | ", "hush · dev / plum · Private / diary"
	check("bob", "/tasks?list=team", "", "My tasks · Inbox* · All tasks · [team] · zeta / seeds+", edit+left, "/tasks?list=team")
	check("bob", "/tasks?list=hush", "", pinned+" · [hush]", edit+left, "/tasks?list=hush")
	check("bob, sharing", "/tasks", "", "My tasks · [All tasks] · team · zeta / seeds+", " | "+left, "/tasks")
	check("alice", "/tasks", "", "[All tasks] · hush · team · zeta / seeds+", " | ", "/tasks")
	check("dana", "/tasks?list=mine", "", "[My tasks] · Inbox* · All tasks · hush · team", "All tasks^ · hush^ · team^ | ", "/tasks?list=mine")
	for _, target := range []string{"/page/main/p", "/edit/main/p", "/changes", "/updates", "/notes", "/spaces", "/search"} {
		check("bob", target, "", pinned, edit+left, "/tasks?list=mine")
	}
	check("alice", "/page/main/p", taskPlaceCookie("list:hush"), "All tasks · hush · team · zeta / seeds+", " | ", "/tasks?list=hush")
	check("dana", "/page/main/p", taskPlaceCookie("list:dev/plum"), "My tasks · Inbox* · All tasks · hush · team", "All tasks^ · hush^ · team^ | ", "/tasks?list=mine")
	for key, back := range map[string]string{"mine": "/tasks?list=mine", "all": "/tasks", "inbox": "/tasks?list=inbox", "list:team": "/tasks?list=team", "list:nope": "/tasks?list=mine",
		"list:private/diary": "/tasks?list=private/diary", "list:dev/plum": "/tasks?list=dev/plum"} {
		check("bob", "/page/main/p", taskPlaceCookie(key), pinned, edit+left, back)
	}
	// None chosen, or a pin of a list that is gone alone.
	for _, pins := range []string{`[]`, `["gone"]`} {
		own := `{"lists": [], "pinned": ` + pins + `}`
		wikitest.ByHand(t, wk, "~/dana/home/_tasks/lists.json", &own)
		wikitest.ByHand(t, wk, "~/alice/home/_tasks/lists.json", &own)
		check("dana", "/notes", "", "My tasks · Inbox* · All tasks", "All tasks^ | hush · team", "/tasks?list=mine")
		check("dana", "/tasks?list=hush", "", "My tasks · Inbox* · All tasks · [hush]", "All tasks^ | hush · team", "/tasks?list=hush")
		check("dana, sharing", "/notes", "", "My tasks · All tasks · hush · team", " | ", "/tasks?list=mine")
		check("alice", "/notes", "", "All tasks · hush · team · zeta / seeds+", " | ", "/tasks")
	}
	// All tasks can go, but on its own page; who has no list keeps it. It is no choice of lists.
	own := `{"lists": [], "all_hidden": true}`
	wikitest.ByHand(t, wk, "~/dana/home/_tasks/lists.json", &own)
	check("dana", "/notes", "", "My tasks · Inbox* · hush · team", "hush^ · team^ | All tasks", "/tasks?list=mine")
	check("dana", "/tasks", "", "My tasks · Inbox* · [All tasks] · hush · team", "hush^ · team^ | All tasks", "/tasks")
	check("dana, sharing", "/notes", "", "My tasks · hush · team", " | All tasks", "/tasks?list=mine")
	own = `{"lists": [], "pinned": ["team"], "all_hidden": true}` // a viewer couldn't get it back
	wikitest.ByHand(t, wk, "~/alice/home/_tasks/lists.json", &own)
	check("alice", "/notes", "", "All tasks · team", " | hush · zeta / seeds", "/tasks")
	gitDoorSpaceFile(t, wk, "dev", "title = Moonlit quince\narchived = yes\nmembers = bob:owns\n")
	check("bob", "/tasks?list=dev/plum", "", pinned+" · [Moonlit quince / plum+]", "All tasks^ · team^ · zeta / seeds^ | hush · Moonlit quince / plum · Private / diary", "/tasks?list=dev/plum")
	if body := gatesDo(t, h, "GET", "localhost:5000", "/tasks", nil, nil).Body.String(); strings.Contains(body, "lists-rail") || strings.Contains(body, "team") {
		t.Error("a visitor reads the lists")
	}
}

// Which spaces and lists have a line is one rule: once the user has chosen, be
// it none, the pinned ones in their order and the one on screen; before, all of
// ten, above that five of each half, the one on screen among them, then the ones
// opened last. Edit mode has the pinned ones ticked, or those lines.
func TestASectionsLinesFollowOneRule(t *testing.T) {
	t.Parallel()
	ten := strings.Fields("a b c d e f g h i j")
	eleven := append(slices.Clone(ten), "k")
	for _, c := range []struct {
		chosen bool
		halves []named
		want   string
		ticked string // "": the lines
	}{
		{false, []named{{names: ten, here: "j"}}, "a b c d e f g h i j", ""},
		{false, []named{{names: eleven}}, "a b c d e", ""},
		{false, []named{{names: eleven, here: "k", recent: []string{"j", "nope"}}}, "a b c j k", ""},
		{true, []named{{names: eleven, here: "k", pins: []string{"c", "b"}, recent: []string{"j"}}}, "c b k", "c b"},
		{false, []named{{names: ten[:2]}, {names: ten, here: "j"}}, "a b | a b c d j", ""},
		{true, []named{{names: ten[:2], here: "b"}, {names: ten, pins: []string{"d"}}}, "b | d", " | d"},
		{true, []named{{names: ten[:2], here: "b"}, {names: ten}}, "b | ", " | "},
		{false, []named{{}}, "", ""},
	} {
		said := func(halves [][]string) string {
			var got []string
			for _, half := range halves {
				got = append(got, strings.Join(half, " "))
			}
			return strings.Join(got, " | ")
		}
		lines, ticked := withLines(c.chosen, c.halves...)
		if got := said(lines); got != c.want {
			t.Errorf("%+v: %s, want %s", c.halves, got, c.want)
		}
		if got := said(ticked); got != cmp.Or(c.ticked, c.want) {
			t.Errorf("%+v: ticked %s, want %s", c.halves, got, cmp.Or(c.ticked, c.want))
		}
	}
}

// A tick answers with the lines, the last one, edit mode and, on the Tasks
// page, the row and the ⋯ menu's Pin as that view has them from then on, and
// leaves the view last shown; one made already changes nothing. The first
// change keeps what is ticked, or else what has a line; one after it doesn't,
// nor one after the last was unticked; so an order. A list that isn't there or
// not theirs is one answer. While some lists can't be read the sidebar says so,
// and the first change is refused, as one of those may have a line.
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
	pin := func(who, list, pin, at, place string, shown ...string) *httptest.ResponseRecorder {
		return do(who, "POST", "/tasks/pin-list", url.Values{"list": {list}, "pin": {pin}, "drawn": {"1"}, "at": {at}, "place": {place}, "shown": shown})
	}
	order := func(shown []string, lists ...string) *httptest.ResponseRecorder {
		return do("bob", "POST", "/tasks/pin-order", url.Values{"list": lists, "drawn": {"1"}, "at": {"/notes"}, "shown": shown})
	}
	kept := func() string {
		return strings.Join(wk.Access.TaskFiles.ReadLists(taskmodel.UserOwner("bob")).Pinned, " ")
	}
	part := func(body, from, to string) string {
		_, after, ok := strings.Cut(body, from)
		inside, _, end := strings.Cut(after, to)
		return map[bool]string{true: inside}[ok && end]
	}
	for _, c := range []struct{ list, pin, page, at, place, pins, shown string }{
		{"hush", "0", "/page/main/p", "/page/main/p", "", "team dev/plum", "team hush nope dev/plum"},
		{"dev/plum", "0", "/notes", "/notes", "", "team", "hush dev/plum"},
		{"team", "0", "/notes", "/notes", "", "", ""},
		{"hush", "1", "/page/main/p", "/page/main/p", "", "hush", "team dev/plum"},
		{"dev/plum", "1", "/tasks?list=team", "/tasks", "list:team", "hush dev/plum", ""},
		{"dev/plum", "1", "/tasks?list=dev/plum", "/tasks", "list:dev/plum", "hush dev/plum", ""},
		{"hush", "0", "/tasks", "/tasks", "all", "dev/plum", ""},
		{"dev/plum", "0", "/notes", "/notes", "list:nope", "", ""},
	} {
		w := pin("bob", c.list, c.pin, c.at, c.place, strings.Fields(c.shown)...)
		if w.Code != 200 || len(w.Result().Cookies()) > 0 {
			t.Fatalf("%+v: %d, %v", c, w.Code, w.Result().Cookies())
		}
		if got := kept(); got != c.pins {
			t.Errorf("%+v: the pins are %s", c, got)
		}
		page, onTasks := do("bob", "GET", c.page, nil).Body.String(), c.at == "/tasks"
		for _, p := range []struct {
			from, to string
			there    bool
		}{
			{`<div class="lists-rail"`, "\n</div>", true}, {`data-module="more-lists" role="menu"`, "</div></div>", true},
			{`class="nav-dots" data-of="more-lists"`, "</a>", true}, {`<div class="nav-edit" role="group" aria-label="Lists`, "\n</div>", true},
			{`<nav class="tasks-places"`, "</nav>", onTasks},
		} {
			drawn, there := part(w.Body.String(), p.from, p.to), part(page, p.from, p.to)
			if drawn != there || (drawn != "") != p.there {
				t.Errorf("%+v: %s is drawn\n%s\non the page\n%s", c, p.from, drawn, there)
			}
		}
	}
	for _, c := range []struct{ tick, lines string }{{"0", "My tasks · Inbox*"}, {"1", "My tasks · Inbox* · All tasks"}} { // All tasks, no list
		w := do("bob", "POST", "/tasks/pin-list", url.Values{"view": {"all"}, "pin": {c.tick}, "drawn": {"1"}, "at": {"/notes"}, "shown": {"team"}})
		if got, _ := sidebarLists(do("bob", "GET", "/notes", nil).Body.String()); w.Code != 200 || got != c.lines || kept() != "" || strings.Contains(w.Body.String(), "lists-rail-all") != (c.tick == "1") {
			t.Errorf("All tasks ticked %s: %d, the lines are %s, the pins %s", c.tick, w.Code, got, kept())
		}
	}
	for _, list := range []string{"nope", "dev/plum", "dev/nope"} {
		if w := pin("dana", list, "1", "/notes", ""); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), pinNoList) {
			t.Errorf("dana's pin of %s: %d %s", list, w.Code, w.Body)
		}
	}
	neverChose := func() {
		none := `{"lists": []}`
		wikitest.ByHand(t, wk, "~/bob/home/_tasks/lists.json", &none)
	}
	for tick, want := range map[string]string{"1": "hush team dev/plum", "0": "team dev/plum"} { // as Pin in the ⋯ menu, which sends no ticks
		neverChose()
		if pin("bob", "hush", tick, "/notes", ""); kept() != want {
			t.Errorf("a first change (%s) without the ticks: %s, want %s", tick, kept(), want)
		}
	}
	neverChose()
	for _, c := range []struct{ shown, lists, pins string }{{"team hush", "hush nope team", "hush team"}, {"", "team", "team hush"}, {"dev/plum", "team hush", "team hush"}} {
		if w := order(strings.Fields(c.shown), strings.Fields(c.lists)...); w.Code != 200 || kept() != c.pins || !strings.Contains(w.Body.String(), `class="nav-edit-row"`) {
			t.Errorf("the order %+v: %d, %s", c, w.Code, kept())
		}
	}
	for _, list := range []string{"team", "hush"} {
		pin("bob", list, "0", "/notes", "")
	}
	const unread = `<p class="nav-unread">Some lists can't be read now</p>`
	if w := pin("bob", "dev/plum", "1", "/notes", "", "dev/plum"); w.Code != 200 || kept() != "dev/plum" || strings.Contains(w.Body.String(), unread) {
		t.Fatalf("dev/plum's pin: %d %s", w.Code, w.Body)
	}
	wikitest.TasksUnread(t, wk, "dev", "lists.json")
	if page := do("bob", "GET", "/notes", nil).Body.String(); !strings.Contains(html.UnescapeString(page), unread) {
		t.Error("the page doesn't say that lists are unread")
	} else if !strings.Contains(html.UnescapeString(page), `<p id="lists.unread" class="has-line">Some lists can't be read now</p><div class="nav-half" role="none"><a href="/tasks?list=mine" role="menuitem"`) {
		t.Error("the strip's menu doesn't say that lists are unread")
	}
	// First dev's lists can't be read, then dev's own file, with a pin of its list and with none.
	for _, broken := range []string{"lists", "space"} {
		if broken == "space" {
			gitDoorSpaceFile(t, wk, "dev", spacesUntoldBad)
		}
		neverChose()
		for what, w := range map[string]*httptest.ResponseRecorder{"a tick": pin("bob", "team", "1", "/notes", "", "hush"), "Pin": pin("bob", "team", "1", "/notes", ""),
			"an order": order([]string{"hush", "team"}, "team", "hush"), "Pin in the menu": do("bob", "POST", "/tasks/pin-list", url.Values{"list": {"team"}, "pin": {"1"}})} {
			if w.Code != map[bool]int{true: http.StatusServiceUnavailable, false: http.StatusInternalServerError}[what == "Pin in the menu"] || !strings.Contains(w.Body.String(), pinListsUnread) || kept() != "" {
				t.Errorf("%s, dev's %s unread: %d %s, %s", what, broken, w.Code, w.Body, kept())
			}
		}
		// Once chosen, a change loses nothing: the pin of the one unread stays.
		own := `{"lists": [], "pinned": ["dev/plum"]}`
		wikitest.ByHand(t, wk, "~/bob/home/_tasks/lists.json", &own)
		if w := pin("bob", "team", "1", "/notes", "", "hush"); w.Code != 200 || kept() != "dev/plum team" {
			t.Errorf("dev's %s unread, its list pinned: %d %s, %s", broken, w.Code, w.Body, kept())
		}
	}
}

// A list made in the web starts pinned, and with it, until its user has chosen,
// the lists that have a line; where those can't be told it is made, not pinned.
func TestAListMadeInTheWebKeepsTheOthersLines(t *testing.T) {
	t.Parallel()
	wk, do := brokenPastWeb(t)
	form := func(name, pin string) { do("bob", "POST", "/tasks/new-list", url.Values{"name": {name}, "pin": {pin}}) }
	kept := func(what, want string) {
		t.Helper()
		if got := strings.Join(wk.Access.TaskFiles.ReadLists(taskmodel.UserOwner("bob")).Pinned, " "); got != want {
			t.Errorf("%s: the pins are %q, want %q", what, got, want)
		}
	}
	made := func(name, pinned string) {
		t.Helper()
		if w := brokenPastJSON(t, wk, "bob", "/api/tasks/lists", `{"name": "`+name+`"}`); w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"pinned":`+pinned) {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	form("team", "0")
	form("hush", "0")
	kept("pin=0", "")
	form("shed", "1")
	kept("the dialog", "hush team shed")
	for _, list := range []string{"hush", "team", "shed"} {
		do("bob", "POST", "/tasks/pin-list", url.Values{"list": {list}, "pin": {"0"}})
	}
	made("fern", "true")
	kept("the first after none", "fern")
	made("attic", "true")
	kept("the second", "fern attic")
	none := `{"lists": []}`
	wikitest.ByHand(t, wk, "~/bob/home/_tasks/lists.json", &none)
	gitDoorSpaceFile(t, wk, "dev", spacesUntoldBad)
	made("plum", "false")
	kept("a space unread", "")
	broken := "{nonsense"
	wikitest.ByHand(t, wk, "~/bob/home/_tasks/lists.json", &broken)
	// Said where the page stays, and on the list's view where it opens; not of a list that is pinned.
	if w := brokenPastJSON(t, wk, "bob", "/api/tasks/lists", `{"name": "moss"}`); w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"unpinned":"`+listUnpinned) {
		t.Errorf("moss: %d %s", w.Code, w.Body)
	}
	opened := func(name, pin string, said bool) string {
		t.Helper()
		w := do("bob", "POST", "/tasks/new-list", url.Values{"name": {name}, "pin": {pin}})
		at := w.Header().Get("Location")
		if w.Code != http.StatusFound || strings.Contains(at, "unpinned") != said {
			t.Errorf("%s: %d %s", name, w.Code, at)
		}
		if body := html.UnescapeString(do("bob", "GET", at, nil).Body.String()); strings.Contains(body, listUnpinned) != said || !strings.Contains(body, "List: "+name) {
			t.Errorf("%s, at %s: says so %v, want %v", name, at, !said, said)
		}
		return at
	}
	opened("nopin", "0", false)
	at := opened("reed", "1", true)
	pinned := `{"lists": [], "pinned": ["reed"]}`
	wikitest.ByHand(t, wk, "~/bob/home/_tasks/lists.json", &pinned)
	if strings.Contains(html.UnescapeString(do("bob", "GET", at, nil).Body.String()), listUnpinned) {
		t.Error("said of a list pinned since")
	}
	opened("sedge", "1", false)
}
