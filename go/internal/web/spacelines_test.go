package web

import (
	"html"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// Which spaces have a line in sight: at most five, the one on screen always,
// then the ones opened last, in the order of their names; a name that isn't
// among theirs is in none, whatever the cookie or the view says.
func TestTheLinesInSightAreTheSpacesOpenedLast(t *testing.T) {
	names := strings.Fields("a b c d e f g h")
	for _, c := range []struct{ recent, current, want string }{
		{"", "", "a b c d e"},
		{"h g", "", "a b c g h"},
		{"h g f e d", "", "d e f g h"},
		{"h g f e d", "a", "a e f g h"}, // the view's, before its cookie: the one opened longest ago goes
		{"h g f e d", "h", "d e f g h"},
		{"x h ../y h", "zz", "a b c d h"}, // no one's, and one twice
	} {
		if got := strings.Join(shownOf(names, strings.Fields(c.recent), c.current), " "); got != c.want {
			t.Errorf("recent %q on %q: %s, want %s", c.recent, c.current, got, c.want)
		}
	}
	if got := shownOf(nil, names, "a"); len(got) != 0 {
		t.Errorf("without spaces: %v", got)
	}
	if strings.Join(names, " ") != "a b c d e f g h" {
		t.Errorf("the names given are changed: %v", names)
	}
}

var spaceLineRE = regexp.MustCompile(`(?s)<a href="([^"]*)" class="(module-link|nav-space)[^"]*"[^>]*?(?: aria-current="(\w+)")?>.*?<span class="module-label">([^<]*)</span>`)

// spaceLines: alice in seven spaces, one of them archived, and bob's hidden
// one beside them; alice with six private spaces besides her own, bob in
// two spaces, one archived, carol in one and an archived one, dana in none.
// It gives the page a user gets at a path with the cookies given, and its
// lines of spaces: each its label, with * where it is the view's, + where one
// of its lines is.
func spaceLines(t *testing.T) (wk *wiki.Wiki, get func(user, path, cookies string) (page, lines string)) {
	t.Helper()
	pages := map[string]string{"main/index": "# M\n", "~/alice/home/index": "# Own\n", "~/alice/home/sub/x": "# X\n"}
	files := map[string]string{
		"apple": "title = Apple tree\nmembers = alice:owns, bob:writes\n", "beech": "members = alice:reads\n",
		"cedar": "members = alice:owns\n", "douglas": "members = alice:owns\n", "elm": "members = alice:owns\n",
		"fir": "members = alice:owns, carol:owns\n", "gum": "title = Moonlit quince\nmembers = bob:owns\n",
		"old": "title = Old barn\nmembers = alice:owns, bob:owns, carol:owns\narchived = yes\n",
	}
	for _, name := range []string{"fir", "gum", "old"} {
		pages[name+"/index"], pages[name+"/sub/p"] = "# "+name+"\n", "# P\n"
	}
	for _, name := range strings.Fields("p1 p2 p3 p4 p5 p6") {
		files["~alice/"+name] = "title = Journal " + name + "\n"
		pages["~/alice/"+name+"/index"] = "# J\n"
	}
	wk = wikitest.New(t, pages)
	wikitest.Set(t, &people.ReloadEvery, 0)
	wikitest.WithGroups(t, wk, nil, "alice", "bob", "carol", "dana")
	for name, text := range files {
		gitDoorSpaceFile(t, wk, name, text)
	}
	h := web(wk).NewHandler()
	gatesDo(t, h, "GET", "localhost:5000", "/login", nil, nil) // the files taken up
	return wk, func(user, path, cookies string) (string, string) {
		t.Helper()
		header := http.Header{}
		if user != "" {
			header.Set("Cookie", gateSession(t, wk, user).String()+"; "+cookies)
		}
		w := gatesDo(t, h, "GET", "localhost:5000", path, header, nil)
		body := html.UnescapeString(w.Body.String())
		_, after, ok := strings.Cut(body, `<div class="sidebar-places">`)
		if w.Code != 200 || !ok {
			t.Fatalf("%s at %s: %d, sidebar's places %v", user, path, w.Code, ok)
		}
		nav, _, _ := strings.Cut(after, "</nav>")
		var lines []string
		for _, m := range spaceLineRE.FindAllStringSubmatch(nav, -1) {
			lines = append(lines, m[4]+map[string]string{"page": "*", "true": "+"}[m[3]])
		}
		return body, strings.Join(lines, " · ")
	}
}

const spaceLinesPrivate = " · Private · Journal p1 · Journal p2 · Journal p3 · Journal p4 · Journal p5 · All private spaces"

// The spaces' lines, and which is the view's: with several, some and the
// line to them all; with one its own, current only there and on Spaces; an
// archived space in none, its view the section's with several and no
// line's else.
func TestASpaceHasALineInTheSidebar(t *testing.T) {
	_, get := spaceLines(t)
	for _, c := range []struct{ who, path, cookie, want string }{
		{"alice", "/page/main/index", "", "Apple tree · beech · cedar · douglas · elm · All your spaces" + spaceLinesPrivate},
		{"alice", "/page/main/index", "fir.elm", "Apple tree · beech · cedar · elm · fir · All your spaces" + spaceLinesPrivate},
		{"alice", "/page/fir/index", "", "Apple tree · beech · cedar · douglas · fir* · All your spaces+" + spaceLinesPrivate},
		{"alice", "/folder/fir/sub", "", "Apple tree · beech · cedar · douglas · fir* · All your spaces+" + spaceLinesPrivate},
		{"alice", "/folder/fir", "", "Apple tree · beech · cedar · douglas · fir* · All your spaces+" + spaceLinesPrivate},
		{"alice", "/spaces", "", "Apple tree · beech · cedar · douglas · elm · All your spaces*" + spaceLinesPrivate},
		{"alice", "/page/old/index", "old", "Apple tree · beech · cedar · douglas · elm · All your spaces*" + spaceLinesPrivate},
		{"alice", "/folder/old/sub", "old", "Apple tree · beech · cedar · douglas · elm · All your spaces*" + spaceLinesPrivate},
		{"alice", "/folder/~/alice/home/sub", "", "Apple tree · beech · cedar · douglas · elm · All your spaces" + strings.Replace(spaceLinesPrivate, "Private", "Private*", 1)},
		{"alice", "/page/~/alice/p6/index", "", "Apple tree · beech · cedar · douglas · elm · All your spaces · Private+ · Journal p1 · Journal p2 · Journal p3 · Journal p4 · Journal p6* · All private spaces"},
		{"bob", "/page/gum/index", "", "Apple tree · Moonlit quince* · All your spaces+ · Private"},
		{"carol", "/page/fir/index", "", "fir* · Private"},
		{"carol", "/spaces", "", "fir* · Private"},
		{"carol", "/page/old/index", "", "fir · Private"},
		{"carol", "/folder/old/sub", "", "fir · Private"},
		{"dana", "/page/main/index", "", "Private"},
	} {
		page, got := get(c.who, c.path, "zone-recent-spaces="+c.cookie)
		if got != c.want {
			t.Errorf("%s at %s: %s\nwant %s", c.who, c.path, got, c.want)
		}
		// Only the section's own link is the one the scripts look for.
		if n := strings.Count(page, `class="module-link" data-module="spaces"`); n > 1 || strings.Contains(page, `class="nav-space" data-`) {
			t.Errorf("%s at %s: %d links to Spaces, or a line the scripts take for one", c.who, c.path, n)
		}
		// The phone's tab says Spaces, and is the view's wherever a space's is.
		_, bar, _ := strings.Cut(page, `<nav class="action-buttons"`)
		if tab := regexp.MustCompile(`data-module="spaces"[^>]* aria-current="page"`).MatchString(bar); tab != regexp.MustCompile(`^/(\w+/(fir|gum|old)\b|spaces$)`).MatchString(c.path) {
			t.Errorf("%s at %s: the tab is the view's: %v", c.who, c.path, tab)
		}
	}
}

// A line has the space's name beside its title only where another space
// the user is in has that title; one they aren't in tells nothing by it.
func TestALineHasTheNameWhereTitlesMeet(t *testing.T) {
	wk, get := spaceLines(t)
	gitDoorSpaceFile(t, wk, "beech", "title = Apple tree\nmembers = alice:reads\n")
	gitDoorSpaceFile(t, wk, "cedar", "title = Moonlit quince\nmembers = alice:owns\n") // as bob's hidden gum
	want := "Apple tree (apple) · Apple tree (beech) · Moonlit quince · douglas · elm · All your spaces" + spaceLinesPrivate
	if _, lines := get("alice", "/page/main/index", ""); lines != want {
		t.Errorf("lines %q, want %q", lines, want)
	}
}

// No page names a space its reader isn't in, whatever the cookie says: not a
// hidden one, an archived one, one that doesn't exist or another user's
// private one; a cookie broken or too long is as none.
func TestAPlantedCookieNamesNoSpace(t *testing.T) {
	_, get := spaceLines(t)
	_, plain := get("alice", "/page/main/index", "")
	for _, value := range []string{"gum", "old", "gum.old.nope", "gum.gum", "nope", "fir.", "fir..elm", "fir.Gum", "fir.~alice", strings.Repeat("fir.", 9) + "fir", "fir." + strings.Repeat("x", 400)} {
		page, got := get("alice", "/page/main/index", "zone-recent-spaces="+value)
		if got != plain {
			t.Errorf("%s: %s\nwant %s", value, got, plain)
		}
		if strings.Contains(page, "gum") || strings.Contains(page, "quince") || strings.Contains(page, "nope") {
			t.Errorf("%s: a space alice isn't in is on the page", value)
		}
	}
	if _, got := get("alice", "/page/main/index", "zone-recent-spaces=gum.fir.old"); got != strings.Replace(plain, "elm", "fir", 1) {
		t.Errorf("fir, hers, isn't chosen among the others: %s", got)
	}
	for _, who := range []string{"carol", "dana"} {
		page, got := get(who, "/page/main/index", "zone-recent-spaces=gum.apple.old")
		if want := map[string]string{"carol": "fir · Private", "dana": "Private"}[who]; got != want || strings.Contains(page, "gum") || strings.Contains(page, "/groups/apple") || strings.Contains(page, "Apple tree") || strings.Contains(page, "Journal") {
			t.Errorf("%s: %s, want %s, or a space not theirs is on the page", who, got, want)
		}
	}
}

// The view of a place its asker doesn't see gives the sidebar no place to
// mark, a folder's as a page's.
func TestAnUnseenFolderIsNoPlaceOfTheSidebars(t *testing.T) {
	wk, _ := spaceLines(t)
	sv := web(wk)
	for _, c := range []struct{ who, path, module, space string }{
		{"bob", "/folder/gum", "spaces", "gum"},
		{"bob", "/history/gum/index", "spaces", "gum"},
		{"alice", "/history/gum/index", "wiki", ""},
		{"alice", "/folder/gum", "wiki", ""},
		{"alice", "/folder/gum/sub", "wiki", ""},
		{"alice", "/page/gum/index", "wiki", ""},
		{"alice", "/folder/nope", "wiki", ""},
		{"alice", "/folder/~/alice/p1", "private", ""},
		{"bob", "/folder/~/alice/p1", "wiki", ""},
		{"bob", "/folder/~/alice/home/sub", "wiki", ""},
		{"alice", "/folder/", "wiki", ""},
		{"alice", "/folder/fir/../gum", "wiki", ""},
	} {
		module, at := sv.placeViewed(access.AsUser(c.who), c.path)
		if module != c.module || at.Name != c.space && module != "private" || module == "wiki" && at != (wiki.Place{}) {
			t.Errorf("%s at %s: %q, %+v", c.who, c.path, module, at)
		}
	}
}

// A space whose file can't be read or says nothing is no one's: it isn't
// named, and the others aren't more.
func TestASpaceThatCantBeReadHasNoLine(t *testing.T) {
	wk, get := spaceLines(t)
	gitDoorSpaceFile(t, wk, "apple", "title = Apple tree\nmembers = alice:owns\nmembers = every one of them\nwhat\n")
	gitDoorSpaceFile(t, wk, "beech", "")
	file := filepath.Join(wk.Store.Cfg.Data, ".zone", "spaces", "cedar")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(file, 0o700); err != nil { // read as a file, an error
		t.Fatal(err)
	}
	page, got := get("alice", "/page/main/index", "zone-recent-spaces=apple.beech.cedar")
	if want := "douglas · elm · fir · All your spaces" + spaceLinesPrivate; got != want {
		t.Errorf("%s\nwant %s", got, want)
	}
	nav, _, _ := strings.Cut(page, "<main")
	for _, not := range []string{"/groups/apple", "/groups/beech", "/groups/cedar", "/groups/gum"} {
		if strings.Contains(nav, not) {
			t.Errorf("%s is named", not)
		}
	}
}

// Sharing mode names no space around the page, made or private, one or
// several, on a page of one either: the words Spaces and Private alone.
func TestSharingModeHasNoSpacesLine(t *testing.T) {
	wk, get := spaceLines(t)
	for _, c := range []struct{ who, path, want string }{
		{"alice", "/page/main/index", "Spaces · Private"},
		{"alice", "/notes", "Spaces · Private"},
		{"alice", "/page/fir/index", "Spaces* · Private"},
		{"alice", "/page/~/alice/p6/index", "Spaces · Private*"},
		{"bob", "/page/main/index", "Spaces · Private"},
		{"carol", "/page/main/index", "Spaces · Private"},
	} {
		page, got := get(c.who, c.path, "zone-sharing=1; zone-recent-spaces=fir.elm")
		if got != c.want {
			t.Errorf("%s at %s: %s, want %s", c.who, c.path, got, c.want)
		}
		nav, _, _ := strings.Cut(page, "<main")
		_, nav, _ = strings.Cut(nav, `id="the.sidebar"`)
		for _, not := range []string{"nav-space", "sidebar-heading", "/groups/", "Apple", "Journal", "quince", "spaces-menu"} {
			if strings.Contains(nav, not) {
				t.Errorf("%s at %s: %s is around the page", c.who, c.path, not)
			}
		}
	}
	// A visitor, of whom no cookie says more: the wiki alone.
	wikitest.Set(t, &wk.Store.Cfg.Public, store.PublicView)
	header := http.Header{"Cookie": {"zone-recent-spaces=fir.gum"}}
	if body := gatesDo(t, web(wk).NewHandler(), "GET", "localhost:5000", "/page/main/index", header, nil).Body.String(); !strings.Contains(body, `id="the.sidebar"`) ||
		slices.ContainsFunc([]string{"sidebar-places", "nav-space", "/groups/", "gum"}, func(s string) bool { return strings.Contains(body, s) }) {
		t.Error("a visitor's page names a space, or has no sidebar")
	}
}

// The lines cost a view nothing more: what draws them asks the access code
// what it asked before them (whose spaces, where a place is, its words) and
// the store nothing but its layout: no page, list or count is read for one.
// The test reads the source, function by function.
func TestTheSpaceLinesAskNothingOfTheStore(t *testing.T) {
	text, err := os.ReadFile("views.go")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"spacesLink":  "Access.MarkLabel Access.PlaceAt Access.SpaceLabel Access.SpaceTitle Access.WhoSees Store.Layout spaceLabels",
		"spaceLabels": "Access.PlaceAt Access.SpaceLabel Store.Layout",
		"privateLink": "Access.HomeURL Access.MarkLabel",
		"placeViewed": "Access.IsQuicknote Access.PlaceIn Access.PlaceOf Access.PrivatePlaces Access.Sees",
	} {
		_, body, ok := strings.Cut(string(text), "func (sv *Server) "+name+"(")
		if !ok {
			t.Errorf("no %s", name)
			continue
		}
		body, _, _ = strings.Cut(body, "\n}\n")
		var asked []string
		for _, m := range regexp.MustCompile(`sv\.(?:wk\.)?([\w.]+)\(`).FindAllStringSubmatch(body, -1) {
			asked = append(asked, m[1])
		}
		slices.Sort(asked)
		if got := strings.Join(slices.Compact(asked), " "); got != want {
			t.Errorf("%s asks %s, want %s", name, got, want)
		}
	}
}
