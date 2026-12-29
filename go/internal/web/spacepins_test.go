package web

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// spacePinsSet: user's pins as they are kept.
func spacePinsSet(t *testing.T, wk *wiki.Wiki, user string, pins ...string) {
	t.Helper()
	if !wk.Shared.ChangeWatches(user, func(w *shared.Watched) bool { w.Pins = pins; return true }) {
		t.Fatalf("%s's pins weren't written", user)
	}
}

// spacePinsPost: user pins (pin=1) or unpins space, on the view at.
func spacePinsPost(t *testing.T, wk *wiki.Wiki, h http.Handler, user, space, pin, at string) *httptest.ResponseRecorder {
	t.Helper()
	return editorChoiceDo(t, wk, h, user, "POST", "/api/pin-space", url.Values{"space": {space}, "pin": {pin}, "at": {at}, "user": {"bob"}}, nil)
}

// With a pin, however few the spaces, the lines are the pinned ones and the
// one on screen, each in its half's order; a pin of a space its user isn't in
// (never was, archived, another's, none at all), of the personal one or the
// main one is no pin and on no page.
func TestPinnedSpacesHaveTheLines(t *testing.T) {
	t.Parallel()
	wk, get := spaceLines(t)
	gitDoorSpaceFile(t, wk, "~carol/logbook", "title = Logbook\n")
	_, plain := get("alice", "/page/main/index", "")
	for _, c := range []struct{ who, pins, path, want string }{
		{"alice", "fir ~/alice/p6 apple", "/page/main/index", "Private · Journal p6 · Apple tree · fir · All your spaces"},
		{"alice", "fir ~/alice/p6", "/page/~/alice/p1/index", "Private+ · Journal p1* · Journal p6 · fir · All your spaces"},
		{"alice", "~/alice/p2", "/page/fir/index", "Private · Journal p2 · fir* · All your spaces"},
		{"alice", "~/alice/p2", "/page/old/index", "Private · Journal p2 · All your spaces*"},
		{"alice", "elm", "/page/main/index", "Private · elm · All your spaces"},
		{"alice", "gum elm nope", "/page/main/index", "Private · elm · All your spaces"},
		{"alice", "gum old nope ~/bob/p1 ~/alice/nope ~/alice/home main p1", "/page/main/index", plain},
		{"bob", "apple", "/page/main/index", "Private · Apple tree · All your spaces"},
		{"bob", "apple", "/page/gum/index", "Private · Apple tree · Moonlit quince* · All your spaces"},
		{"bob", "old ~/bob/home", "/page/main/index", "Private · Apple tree · Moonlit quince · All your spaces"},
		{"carol", "", "/page/main/index", "Private · Logbook · fir · All your spaces"},
		{"carol", "~/carol/logbook", "/page/main/index", "Private · Logbook · All your spaces"}, // her one made space's too
		{"carol", "~/carol/logbook", "/page/fir/index", "Private · Logbook · fir* · All your spaces"},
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
		// A button for each in the one menu, but the default private space.
		if n := strings.Count(page, `class="spaces-menu-pin"`); n != map[string]int{"alice": 12, "bob": 2, "carol": 2}[c.who] {
			t.Errorf("%s has %d buttons to pin", c.who, n)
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
	const with = "Private · elm · Hazel grove · All your spaces"
	for _, c := range []struct{ members, want string }{
		{"alice:owns", with}, {"bob:owns", "Private · elm · All your spaces"}, {"alice:reads, bob:owns", with},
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

var spacePinsPartRE = regexp.MustCompile(`(?s)<div class="nav-spaces" data-of="(?:private|spaces)".*?</div>|<span class="nav-sep"[^>]*>`)

// The route pins and unpins, and answers with the lines as the page at that
// view has them from then on; a private space and a made one of one name are
// two, and their buttons say which is the private one.
func TestPinningASpaceAnswersWithItsLines(t *testing.T) {
	t.Parallel()
	wk, get := spaceLines(t)
	gitDoorSpaceFile(t, wk, "journal", "title = Logbook\nmembers = alice:owns\n")
	gitDoorSpaceFile(t, wk, "~alice/journal", "title = My diary\n")
	h := web(wk).NewHandler()
	for _, c := range []struct{ space, pin, at, pins, want string }{
		{"journal", "1", "/page/main/index", "journal", "Private · Logbook · All your spaces"},
		{"~/alice/journal", "1", "/page/fir/index", "journal ~/alice/journal", "Private · My diary · fir* · Logbook · All your spaces"},
		{"journal", "1", "/page/main/index", "journal ~/alice/journal", "Private · My diary · Logbook · All your spaces"},
		{"journal", "0", "/page/~/alice/p1/index", "~/alice/journal", "Private+ · Journal p1* · My diary · All your spaces"},
		{"~/alice/journal", "0", "/page/main/index", "", spaceLinesPrivate + "Apple tree · beech · cedar · douglas · elm · All your spaces"},
	} {
		w := spacePinsPost(t, wk, h, "alice", c.space, c.pin, c.at)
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
		buttons := regexp.MustCompile(`aria-checked="(\w+)" data-space="([^"]*)" aria-label="([^"]*)"`)
		if told := buttons.FindAllString(html.UnescapeString(w.Body.String()), -1); len(told) == 0 || !slices.Equal(slices.Sorted(slices.Values(told)), slices.Sorted(slices.Values(buttons.FindAllString(page, -1)))) {
			t.Errorf("%+v: the answer's buttons are\n%q\nnot the page's", c, told)
		}
		for _, button := range buttons.FindAllStringSubmatch(page, -1) {
			if want := slices.Contains(strings.Fields(c.pins), button[2]); (button[1] == "true") != want {
				t.Errorf("%+v: %s says %s", c, button[2], button[1])
			}
			if strings.HasSuffix(button[3], ", private, to the sidebar") != strings.HasPrefix(button[2], "~/") {
				t.Errorf("%s has the button %q", button[2], button[3])
			}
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
	if _, err := os.Stat(wk.Shared.WatchPath("alice")); !os.IsNotExist(err) {
		t.Errorf("alice's file: %v", err)
	}
	gitDoorSpaceFile(t, wk, "apple", "members = alice:owns, vera:reads\n")
	if w := spacePinsPost(t, wk, h, "vera", "elm", "1", "/page/main/index"); w.Code != 200 || !slices.Equal(wk.Shared.WatchesOf("vera").Pins, []string{"elm"}) {
		t.Errorf("a viewer's: %d %s", w.Code, w.Body)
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
		if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), pinNoSpace) {
			t.Errorf("%q: %d %s", who, w.Code, w.Body)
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
		wk, _ := spaceLines(t)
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
		}
		if pins := wk.Shared.WatchesOf("alice").Pins; len(pins) > 0 {
			t.Errorf("unread %v: pinned %v", unread, pins)
		}
	}
}
