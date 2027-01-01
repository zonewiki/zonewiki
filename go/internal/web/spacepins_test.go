package web

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// spacePinsSet: user's pins as they are kept; without any they never chose.
func spacePinsSet(t *testing.T, wk *wiki.Wiki, user string, pins ...string) {
	t.Helper()
	if !wk.Shared.ChangeWatches(user, func(w *shared.Watched) bool { w.Pins = pins; return true }) {
		t.Fatalf("%s's pins weren't written", user)
	}
}

// spacePinsPost: user pins (pin=1) or unpins space, on the view at.
func spacePinsPost(t *testing.T, wk *wiki.Wiki, h http.Handler, user, space, pin, at string, shown ...string) *httptest.ResponseRecorder {
	t.Helper()
	return editorChoiceDo(t, wk, h, user, "POST", "/api/pin-space", url.Values{"space": {space}, "pin": {pin}, "at": {at}, "user": {"bob"}, "shown": shown}, nil)
}

// spaceOrderPost: user puts their pinned spaces in the order of spaces.
func spaceOrderPost(t *testing.T, wk *wiki.Wiki, h http.Handler, user string, shown []string, spaces ...string) *httptest.ResponseRecorder {
	t.Helper()
	return editorChoiceDo(t, wk, h, user, "POST", "/api/pin-space-order", url.Values{"space": spaces, "at": {"/page/main/index"}, "user": {"bob"}, "shown": shown}, nil)
}

// Once the user has chosen, however few the spaces, the lines are the pinned
// ones and the one on screen, each half in the pins' order, none where they
// chose none; a pin of a space its user isn't in (never was, archived,
// another's, none at all), of the personal one or the main one has no line and
// is on no page. The only space can be chosen from then on too.
func TestPinnedSpacesHaveTheLines(t *testing.T) {
	t.Parallel()
	wk, get := spaceLines(t)
	for want, pins := range map[string][]string{"Private · fir | 1": nil, "Private | 0": {}} {
		spacePinsSet(t, wk, "carol", pins...)
		page, got := get("carol", "/page/main/index", "")
		if got += " | " + strconv.Itoa(strings.Count(page, `class="nav-edit-row"`)); got != want {
			t.Errorf("carol's only space, pins %#v: %s, want %s", pins, got, want)
		}
	}
	gitDoorSpaceFile(t, wk, "~carol/logbook", "title = Logbook\n")
	for _, c := range []struct{ who, pins, path, want string }{
		{"alice", "fir ~/alice/p6 apple", "/page/main/index", "Private · Journal p6 · fir · Apple tree"},
		{"alice", "fir ~/alice/p6", "/page/~/alice/p1/index", "Private+ · Journal p6 · Journal p1* · fir"},
		{"alice", "~/alice/p2", "/page/fir/index", "Private · Journal p2 · fir*"},
		{"alice", "~/alice/p2", "/page/old/index", "Private · Journal p2"},
		{"alice", "elm", "/page/main/index", "Private · elm"},
		{"alice", "gum elm nope", "/page/main/index", "Private · elm"},
		{"alice", "gum old nope ~/bob/p1 ~/alice/nope ~/alice/home main p1", "/page/main/index", "Private"},
		{"bob", "apple", "/page/main/index", "Private · Apple tree"},
		{"bob", "apple", "/page/gum/index", "Private · Apple tree · Moonlit quince*"},
		{"bob", "old ~/bob/home", "/page/main/index", "Private"},
		{"carol", "", "/page/main/index", "Private"},
		{"carol", "", "/page/fir/index", "Private · fir*"},
		{"carol", "~/carol/logbook", "/page/main/index", "Private · Logbook"}, // her one made space's too
		{"carol", "~/carol/logbook", "/page/fir/index", "Private · Logbook · fir*"},
		{"dana", "fir", "/page/main/index", "Private"},
	} {
		spacePinsSet(t, wk, c.who, strings.Fields(c.pins)...)
		page, got := get(c.who, c.path, "zone-recent-spaces=cedar")
		if got != c.want {
			t.Errorf("%s with %s at %s: %s\nwant %s", c.who, c.pins, c.path, got, c.want)
		}
		if c.who == "alice" && (strings.Contains(page, "gum") || strings.Contains(page, "quince") || strings.Contains(page, "nope")) {
			t.Errorf("%s: a space alice isn't in is on the page", c.pins)
		}
		// A row for each, but the default private space: in edit mode or the ⋯'s menu.
		if n := strings.Count(page, `class="nav-edit-row"`) + strings.Count(page, `class="spaces-menu-row"`); n != map[string]int{"alice": 12, "bob": 2, "carol": 2}[c.who] {
			t.Errorf("%s has %d rows to pin", c.who, n)
		}
	}
}

// A pin of a space its user is taken off shows nowhere, and works again once
// they are back.
func TestAPinOutlastsLeavingTheSpace(t *testing.T) {
	t.Parallel()
	wk, get := spaceLines(t)
	gitDoorSpaceFile(t, wk, "hazel", "title = Hazel grove\nmembers = alice:owns\n")
	spacePinsSet(t, wk, "alice", "hazel", "elm")
	const with = "Private · Hazel grove · elm"
	for _, c := range []struct{ members, want string }{
		{"alice:owns", with}, {"bob:owns", "Private · elm"}, {"alice:reads, bob:owns", with},
	} {
		gitDoorSpaceFile(t, wk, "hazel", "title = Hazel grove\nmembers = "+c.members+"\n")
		page, got := get("alice", "/page/main/index", "")
		if got != c.want {
			t.Errorf("%s: %s, want %s", c.members, got, c.want)
		}
		if c.want != with && strings.Contains(strings.ToLower(page), "hazel") {
			t.Errorf("%s: the page names it", c.members)
		}
		if b, err := os.ReadFile(wk.Shared.WatchPath("alice")); err != nil || !strings.Contains(string(b), `"hazel"`) {
			t.Errorf("%s: the file has %s, %v", c.members, b, err)
		}
	}
}

var spacePinsPartRE = regexp.MustCompile(`(?s)<div class="nav-spaces" data-of="(?:private|spaces)".*?</div>|<a href="/spaces" class="nav-dots".*?</a>`)

// The route pins and unpins, and answers with the lines as the page at that
// view has them from then on; a private space and a made one of one name are
// two, and their rows say which is the private one. The first change keeps what
// is ticked, of theirs alone, one after it doesn't, nor one after the last was
// unticked; an order is kept.
func TestPinningASpaceAnswersWithItsLines(t *testing.T) {
	t.Parallel()
	wk, get := spaceLines(t)
	gitDoorSpaceFile(t, wk, "journal", "title = Logbook\nmembers = alice:owns\n")
	gitDoorSpaceFile(t, wk, "~alice/journal", "title = My diary\n")
	h := web(wk).NewHandler()
	for _, c := range []struct{ space, pin, at, pins, want, shown string }{
		{"elm", "0", "/page/main/index", "beech apple ~/alice/p1", "Private · Journal p1 · beech · Apple tree", "beech apple gum nope elm ~/alice/p1 ~/bob/p1"},
		{"apple", "0", "/page/main/index", "beech ~/alice/p1", "Private · Journal p1 · beech", "elm apple"},
		{"beech", "0", "/page/main/index", "~/alice/p1", "Private · Journal p1", ""},
		{"~/alice/p1", "0", "/page/main/index", "", "Private", ""},
		{"journal", "1", "/page/main/index", "journal", "Private · Logbook", "elm beech"},
		{"~/alice/journal", "1", "/page/fir/index", "journal ~/alice/journal", "Private · My diary · Logbook · fir*", ""},
		{"journal", "1", "/page/main/index", "journal ~/alice/journal", "Private · My diary · Logbook", ""},
		{"journal", "0", "/page/~/alice/p1/index", "~/alice/journal", "Private+ · My diary · Journal p1*", ""},
	} {
		w := spacePinsPost(t, wk, h, "alice", c.space, c.pin, c.at, strings.Fields(c.shown)...)
		page, got := get("alice", c.at, "")
		if w.Code != 200 || got != c.want {
			t.Errorf("%+v: %d, %s", c, w.Code, got)
		}
		if pins := strings.Join(wk.Shared.WatchesOf("alice").Pins, " "); pins != c.pins {
			t.Errorf("%+v: the pins are %q", c, pins)
		}
		nav, _, _ := strings.Cut(page, "</nav>")
		answer, drawn := spacePinsPartRE.FindAllString(html.UnescapeString(w.Body.String()), -1), spacePinsPartRE.FindAllString(nav, -1)
		if len(answer) != 3 || !slices.Equal(answer, drawn) {
			t.Errorf("%+v: the answer has\n%s\nthe page\n%s", c, answer, drawn)
		}
		// Edit mode has the pinned ones, the ⋯'s menu the others.
		rows := regexp.MustCompile(`data-row="([^"]*)">.*?aria-(checked="false" aria-)?label="(Pin [^"]*)"`)
		told := rows.FindAllString(html.UnescapeString(w.Body.String()), -1)
		if len(told) == 0 || !slices.Equal(told, rows.FindAllString(page, -1)) {
			t.Errorf("%+v: the answer's rows are\n%q\nnot the page's", c, told)
		}
		for _, row := range rows.FindAllStringSubmatch(page, -1) {
			if want := slices.Contains(strings.Fields(c.pins), row[1]); (row[2] == "") != want {
				t.Errorf("%+v: %s is ticked: %v", c, row[1], !want)
			}
			if strings.HasPrefix(row[1], "~/") != strings.HasSuffix(row[3], " (private) to the sidebar") {
				t.Errorf("%s is called %q", row[1], row[3])
			}
		}
	}
	for _, c := range []struct {
		kept          []string // nil: never chosen
		shown, spaces string
		pins          []string
	}{
		{[]string{"beech", "~/alice/p1"}, "", "~/alice/p1 gum nope beech elm", []string{"~/alice/p1", "beech"}},
		{[]string{"~/alice/p1", "beech"}, "elm", "beech", []string{"beech", "~/alice/p1"}},
		{nil, "elm beech", "beech elm", []string{"beech", "elm"}},
		{nil, "", "beech elm", nil}, // nothing ticked: no choice of none
		{[]string{}, "elm beech", "beech elm", []string{}},
	} {
		spacePinsSet(t, wk, "alice", c.kept...)
		w := spaceOrderPost(t, wk, h, "alice", strings.Fields(c.shown), strings.Fields(c.spaces)...)
		if pins := wk.Shared.WatchesOf("alice").Pins; w.Code != 200 || !slices.Equal(pins, c.pins) || (pins == nil) != (c.pins == nil) {
			t.Errorf("%+v: %d, %#v", c, w.Code, pins)
		}
	}
	if len(wk.Shared.WatchesOf("bob").Pins) > 0 {
		t.Error("the form's user has a pin")
	}
	if w := spacePinsPost(t, wk, h, "alice", "fir", "yes", "/"); w.Code != http.StatusBadRequest {
		t.Errorf("a pin that is neither: %d", w.Code)
	}
	// A view alice doesn't see is told by nothing.
	hidden, none := spacePinsPost(t, wk, h, "alice", "elm", "1", "/page/gum/index").Body.String(), spacePinsPost(t, wk, h, "alice", "elm", "1", "/page/nope/index").Body.String()
	if hidden != none || !strings.Contains(hidden, "elm") {
		t.Errorf("at a hidden space's page %s\nat no space's %s", hidden, none)
	}
}

// Whatever the menu doesn't offer has one answer, whether it is there or not,
// and writes nothing. A viewer pins as anyone.
func TestAPinOfNoSpaceOfTheirsIsOneAnswer(t *testing.T) {
	t.Parallel()
	wk, _ := spaceLinesAndRoles(t)
	gitDoorSpaceFile(t, wk, "~bob/diary", "title = Bob's\n")
	gitDoorSpaceFile(t, wk, "fir", "members = alice:owns\nended = yes\n")
	h := web(wk).NewHandler()
	want := ""
	for _, space := range []string{"nope", "gum", "old", "fir", "~/bob/diary", "~/bob/nope", "~/bob/home", "~/alice/nope", "~/alice/home", "main", "p1", "elm/", "Elm", "../elm", ""} {
		for _, pin := range []string{"1", "0"} {
			w := spacePinsPost(t, wk, h, "alice", space, pin, "/page/main/index")
			answer := w.Header().Get("Content-Type") + w.Body.String()
			if want == "" {
				want = answer
			}
			if w.Code != http.StatusNotFound || answer != want || !strings.Contains(answer, pinNoSpace) {
				t.Errorf("%q, pin %s: %d %s", space, pin, w.Code, answer)
			}
		}
	}
	// In an order they count for nothing, nor are they said back.
	none := spaceOrderPost(t, wk, h, "alice", nil).Body.String()
	if w := spaceOrderPost(t, wk, h, "alice", []string{"gum", "~/bob/diary"}, "gum", "nope", "~/bob/diary"); w.Code != 200 || w.Body.String() != none {
		t.Errorf("an order of others' spaces: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(wk.Shared.WatchPath("alice")); !os.IsNotExist(err) {
		t.Errorf("alice's file: %v", err)
	}
	gitDoorSpaceFile(t, wk, "apple", "members = alice:owns, vera:reads\n")
	if w := spacePinsPost(t, wk, h, "vera", "elm", "1", "/page/main/index"); w.Code != 200 || !slices.Equal(wk.Shared.WatchesOf("vera").Pins, []string{"elm"}) {
		t.Errorf("a viewer's: %d %s", w.Code, w.Body)
	}
	if w := spaceOrderPost(t, wk, h, "vera", []string{"elm"}, "elm"); w.Code != 200 {
		t.Errorf("a viewer's order: %d %s", w.Code, w.Body)
	}
	// A visitor has none: not by the gates, nor by the route itself, which
	// refuses them before it asks for their menu.
	wikitest.Set(t, &wk.Store.Cfg.Public, store.PublicEdit)
	if w := spacePinsPost(t, wk, h, "", "elm", "1", "/page/main/index"); w.Code != http.StatusFound || !strings.HasPrefix(w.Header().Get("Location"), "/login") {
		t.Errorf("a visitor's: %d", w.Code)
	}
	for _, who := range []string{store.Visitor, ""} {
		r := httptest.NewRequest("POST", "/api/pin-space", strings.NewReader("space=elm&pin=1"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		web(wk).pinSpaceRoute(w, withUser(r, who))
		order := httptest.NewRecorder()
		web(wk).pinSpaceOrderRoute(order, withUser(r, who))
		if w.Code != http.StatusNotFound || order.Code != http.StatusNotFound || strings.Contains(w.Body.String(), pinNoSpace) {
			t.Errorf("%q: %d %s, %d", who, w.Code, w.Body, order.Code)
		}
	}
	if _, err := os.Stat(wk.Shared.WatchPath(store.Visitor)); !os.IsNotExist(err) {
		t.Errorf("the visitor's file: %v", err)
	}
}

// A watch file that can't be read, or written, keeps what it has, and the
// answer says that the pin isn't saved.
func TestAPinThatCantBeKeptSaysSo(t *testing.T) {
	t.Parallel()
	for _, unread := range []bool{true, false} {
		wk, get := spaceLines(t)
		const broken = `{"pins": ["elm"`
		path := ""
		if unread {
			path = editorChoiceFile(t, wk, "alice", broken)
		} else {
			editorChoiceUnwritable(t, wk, "alice")
		}
		w := spacePinsPost(t, wk, web(wk).NewHandler(), "alice", "fir", "1", "/page/main/index")
		if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), pinUnwritten) {
			t.Errorf("unread %v: %d %s", unread, w.Code, w.Body)
		}
		if unread {
			editorChoiceSame(t, path, broken)
			page, _ := get("alice", "/page/main/index", "")
			if !strings.Contains(html.UnescapeString(page), ">Your pinned spaces can't be read now<") || strings.Contains(page, `class="nav-edit-row"`) || !strings.Contains(page, `data-of="spaces" role="menuitem" hidden>Edit<`) {
				t.Error("the section doesn't say that the pins are unread, or offers to choose")
			}
		}
		if pins := wk.Shared.WatchesOf("alice").Pins; len(pins) > 0 {
			t.Errorf("unread %v: pinned %v", unread, pins)
		}
	}
	// Nor is the first change made where a space can't be read, which may have a line.
	wk, _ := spaceLines(t)
	gitDoorSpaceFile(t, wk, "fir", spacesUntoldBad)
	h := web(wk).NewHandler()
	for _, w := range []*httptest.ResponseRecorder{spacePinsPost(t, wk, h, "alice", "elm", "0", "/page/main/index", "elm", "beech"), spaceOrderPost(t, wk, h, "alice", []string{"elm", "beech"}, "beech", "elm")} {
		if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), pinSpacesUnread) || wk.Shared.WatchesOf("alice").Pins != nil {
			t.Errorf("a space unread, never chosen: %d %s, %v", w.Code, w.Body, wk.Shared.WatchesOf("alice").Pins)
		}
	}
	// Once chosen, a change loses nothing: the pin of the one unread stays.
	spacePinsSet(t, wk, "alice", "fir")
	if w := spacePinsPost(t, wk, h, "alice", "elm", "1", "/page/main/index", "beech"); w.Code != 200 || !slices.Equal(wk.Shared.WatchesOf("alice").Pins, []string{"fir", "elm"}) {
		t.Errorf("a space unread, chosen: %d %s, %v", w.Code, w.Body, wk.Shared.WatchesOf("alice").Pins)
	}
}
