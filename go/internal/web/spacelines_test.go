package web

import (
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// Which of many spaces have a line in sight: at most five, the one on screen always,
// then the ones opened last, in the order of their names; a name that isn't
// among theirs is in none, whatever the cookie or the view says.
func TestTheLinesInSightAreTheSpacesOpenedLast(t *testing.T) {
	t.Parallel()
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

// otherLineRE: a line of the sidebar that is no space's but the main one's.
var otherLineRE = regexp.MustCompile(`^<a [^>]*data-module="(wiki|tasks|notes)"`)

// stripIconRE: the strip's Spaces of who is in several made spaces.
var stripIconRE = regexp.MustCompile(`<a href="/spaces" class="module-link" data-module="spaces" title="Your spaces"(?: aria-current="(\w+)")?>`)

// spaceLines: alice in seven spaces, one of them archived, and bob's hidden
// one beside them; alice with six private spaces besides her own, bob in
// two spaces, one archived, carol in one and an archived one, dana in none.
// It gives what spaceLinesOf does.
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
	return spaceLinesOf(t, pages, files, "alice", "bob", "carol", "dana")
}

// spaceLinesOf: a wiki of pages, of the spaces whose files are given by name,
// and of users. It gives the page a user gets at a path with the cookies given, and its
// lines of spaces where the sidebar shows its names: each its label, with *
// where it is the view's, + where another line is.
func spaceLinesOf(t *testing.T, pages, files map[string]string, users ...string) (wk *wiki.Wiki, get func(user, path, cookies string) (page, lines string)) {
	t.Helper()
	wk = wikitest.New(t, pages)
	wikitest.WithGroups(t, wk, nil, users...)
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
		_, after, ok := strings.Cut(body, `id="the.sidebar"`)
		if w.Code != 200 || !ok {
			t.Fatalf("%s at %s: %d, sidebar %v", user, path, w.Code, ok)
		}
		nav, _, _ := strings.Cut(after, "</nav>")
		var lines []string
		for _, m := range spaceLineRE.FindAllStringSubmatch(nav, -1) {
			if otherLineRE.MatchString(m[0]) || (m[1] == "/spaces" || strings.Contains(m[0], " data-strip ")) && m[2] == "module-link" { // the strip's icon
				continue
			}
			lines = append(lines, m[4]+map[string]string{"page": "*", "true": "+"}[m[3]])
		}
		return body, strings.Join(lines, " · ")
	}
}

const spaceLinesPrivate = "Private · Journal p1 · Journal p2 · Journal p3 · Journal p4 · Journal p5 · "

// The spaces' lines, and which is the view's: with one its own, current only
// there and on Spaces; Spaces and an archived space in none, their view the
// strip's icon's with several and no line's else.
func TestASpaceHasALineInTheSidebar(t *testing.T) {
	t.Parallel()
	_, get := spaceLines(t)
	for _, c := range []struct{ who, path, cookie, want string }{
		{"alice", "/page/main/index", "", spaceLinesPrivate + "Apple tree · beech · cedar · douglas · elm"},
		{"alice", "/page/main/index", "fir.elm", spaceLinesPrivate + "Apple tree · beech · cedar · elm · fir"},
		{"alice", "/page/fir/index", "", spaceLinesPrivate + "Apple tree · beech · cedar · douglas · fir*"},
		{"alice", "/folder/fir/sub", "", spaceLinesPrivate + "Apple tree · beech · cedar · douglas · fir*"},
		{"alice", "/folder/fir", "", spaceLinesPrivate + "Apple tree · beech · cedar · douglas · fir*"},
		{"alice", "/spaces", "", spaceLinesPrivate + "Apple tree · beech · cedar · douglas · elm"},
		{"alice", "/page/old/index", "old", spaceLinesPrivate + "Apple tree · beech · cedar · douglas · elm"},
		{"alice", "/folder/old/sub", "old", spaceLinesPrivate + "Apple tree · beech · cedar · douglas · elm"},
		{"alice", "/folder/~/alice/home/sub", "", strings.Replace(spaceLinesPrivate, "Private", "Private*", 1) + "Apple tree · beech · cedar · douglas · elm"},
		{"alice", "/page/~/alice/p6/index", "", "Private+ · Journal p1 · Journal p2 · Journal p3 · Journal p4 · Journal p6* · Apple tree · beech · cedar · douglas · elm"},
		{"bob", "/page/gum/index", "", "Private · Apple tree · Moonlit quince*"},
		{"carol", "/page/fir/index", "", "Private · fir*"},
		{"carol", "/spaces", "", "Private · fir*"},
		{"carol", "/page/old/index", "", "Private · fir"},
		{"carol", "/folder/old/sub", "", "Private · fir"},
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
		// The strip's icon stands for the lines it hides.
		if c.who == "alice" || c.who == "bob" {
			want := map[bool]string{true: "true"}[strings.Contains(got, "fir*") || strings.Contains(got, "quince*")]
			if c.path == "/spaces" || strings.Contains(c.path, "/old/") {
				want = "page"
			}
			if icon := stripIconRE.FindStringSubmatch(page); icon == nil || icon[1] != want {
				t.Errorf("%s at %s: the strip's Spaces is %q, want current %q", c.who, c.path, icon, want)
			}
		}
		// The phone's tab says Spaces, and is the view's wherever a space's is.
		_, bar, _ := strings.Cut(page, `<nav class="action-buttons"`)
		if tab := regexp.MustCompile(`data-module="spaces"[^>]* aria-current="page"`).MatchString(bar); tab != regexp.MustCompile(`^/(\w+/(fir|gum|old)\b|spaces$)`).MatchString(c.path) {
			t.Errorf("%s at %s: the tab is the view's: %v", c.who, c.path, tab)
		}
	}
}

// Private and made spaces count together: up to ten each have a line, over ten
// five of each half at most, the others in the last line; from two on each has a
// row in edit mode, the private ones first, but the default private one. The strip's menus have a half each, a find field over ten.
func TestUpToTenSpacesEachHaveALine(t *testing.T) {
	t.Parallel()
	cases := []struct {
		private, made int
		at            string // MADE, OWN: the page of the last one
		want          string
		menus         string // whose they are, + with a find field
		strip         string // the aria-current of the strip's Spaces, - without one
	}{
		{0, 1, "/page/main/index", "Private · m0", "", ""},
		{1, 0, "/page/main/index", "Private · o0", "private", "-"},
		{1, 0, "/page/OWN/index", "Private+ · o0*", "private", "-"},
		{2, 0, "/page/main/index", "Private · o0 · o1", "private", "-"},
		{2, 0, "/spaces", "Private · o0 · o1", "private", "-"},
		{0, 2, "/page/main/index", "Private · m0 · m1", "spaces", ""},
		{1, 1, "/page/main/index", "Private · o0 · m0", "private", ""},
		{1, 1, "/page/MADE/index", "Private · o0 · m0*", "private", "true"},
		{1, 1, "/spaces", "Private · o0 · m0", "private", "page"},
		{2, 8, "/page/main/index", "Private · o0 · o1 · m0 · m1 · m2 · m3 · m4 · m5 · m6 · m7", "spaces private", ""},
		{8, 2, "/page/main/index", "Private · o0 · o1 · o2 · o3 · o4 · o5 · o6 · o7 · m0 · m1", "spaces private", ""},
		{2, 9, "/page/MADE/index", "Private · o0 · o1 · m0 · m1 · m2 · m3 · m8*", "spaces private", "true"},
		{9, 2, "/page/OWN/index", "Private+ · o0 · o1 · o2 · o3 · o8* · m0 · m1", "spaces private", ""},
		{10, 1, "/page/main/index", "Private · o0 · o1 · o2 · o3 · o4 · m0", "private+", ""},
		{10, 1, "/page/MADE/index", "Private · o0 · o1 · o2 · o3 · o4 · m0*", "private+", "true"},
		{0, 11, "/page/main/index", "Private · m0 · m1 · m10 · m2 · m3", "spaces+", ""},
	}
	named := func(before string, n int) (names []string) {
		for i := range n {
			names = append(names, before+strconv.Itoa(i))
		}
		return names
	}
	pages, files, users := map[string]string{"main/index": "# M\n"}, map[string]string{}, []string{}
	for _, c := range cases {
		who := "u" + strconv.Itoa(c.private) + "x" + strconv.Itoa(c.made)
		if slices.Contains(users, who) {
			continue
		}
		users = append(users, who)
		for _, name := range named("o", c.private) {
			files["~"+who+"/"+name], pages["~/"+who+"/"+name+"/index"] = "title = "+name+"\n", "# P\n"
		}
		for i, name := range named(who+"-m", c.made) {
			files[name], pages[name+"/index"] = "title = m"+strconv.Itoa(i)+"\nmembers = "+who+":owns\n", "# P\n"
		}
	}
	_, get := spaceLinesOf(t, pages, files, users...)
	for _, c := range cases {
		who := "u" + strconv.Itoa(c.private) + "x" + strconv.Itoa(c.made)
		private, made := []string{"/private"}, []string{}
		for _, name := range named("o", c.private) {
			private = append(private, "/page/~/"+who+"/"+name+"/index")
		}
		for _, name := range named(who+"-m", c.made) {
			made = append(made, "/groups/"+name)
		}
		slices.Sort(made)
		at := strings.NewReplacer("OWN", "~/"+who+"/o"+strconv.Itoa(c.private-1), "MADE", who+"-m"+strconv.Itoa(c.made-1)).Replace(c.at)
		page, got := get(who, at, "")
		if got != c.want {
			t.Errorf("%d and %d at %s: %s\nwant %s", c.private, c.made, c.at, got, c.want)
		}
		strip := "-"
		nav, _, _ := strings.Cut(page, "</nav>")
		if m := regexp.MustCompile(`class="module-link" data-module="spaces"[^>]*?(?: aria-current="(\w+)")?>`).FindStringSubmatch(nav); m != nil {
			strip = m[1]
		}
		if strip != c.strip {
			t.Errorf("%d and %d at %s: the strip's Spaces is %q, want %q", c.private, c.made, c.at, strip, c.strip)
		}
		var menus []string
		for _, m := range regexp.MustCompile(`(?s)<div class="spaces-menu [^>]*data-module="(spaces|private)".*?</div>`).FindAllStringSubmatch(page, -1) {
			menus = append(menus, m[1]+map[bool]string{true: "+"}[strings.Contains(m[0], `type="search"`)])
			want := map[string][]string{"spaces": append(slices.Clone(made), "/spaces"), "private": private}[m[1]]
			var items []string
			for _, item := range sidebarMenuRE.FindAllStringSubmatch(m[0], -1) {
				items = append(items, item[1])
			}
			if !slices.Equal(items, want) {
				t.Errorf("%d and %d: the menu %s has %v, want %v", c.private, c.made, m[1], items, want)
			}
		}
		// Edit mode has a row for each with a line, the ⋯'s menu for the others, and
		// says how many, the private ones first in both.
		rowsOf := func(part string) (private, shared []string) { // the line between the halves parts them
			half := &private
			for _, row := range regexp.MustCompile(`<hr class="(?:nav-edit|task-menu)-sep"|data-row="([^"]*)"`).FindAllStringSubmatch(part, -1) {
				if row[1] == "" {
					half = &shared
				} else {
					*half = append(*half, row[1])
				}
			}
			return private, shared
		}
		_, menu, _ := strings.Cut(page, `data-module="more-spaces" role="menu"`)
		menu, _, _ = strings.Cut(menu, `class="spaces-menu-end"`)
		editPrivate, editShared := rowsOf(nav)
		leftPrivate, leftShared := rowsOf(menu)
		var wantPrivate []string
		for _, name := range named("o", c.private) {
			wantPrivate = append(wantPrivate, "~/"+who+"/"+name)
		}
		for _, half := range []struct{ edit, left, want []string }{{editPrivate, leftPrivate, wantPrivate}, {editShared, leftShared, named(who+"-m", c.made)}} {
			if got := slices.Concat(half.edit, half.left); !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(half.want))) {
				t.Errorf("%d and %d: the rows are %v, want %v", c.private, c.made, got, half.want)
			}
		}
		lined := strings.Count(got, " · ")
		if n := len(editPrivate) + len(editShared); n != lined {
			t.Errorf("%d and %d at %s: %d rows in edit mode for %d lines", c.private, c.made, c.at, n, lined)
		}
		title := `title="Edit or manage"`
		if left := c.private + c.made - lined; left > 0 {
			title = fmt.Sprintf(`data-left aria-label="Spaces: %d more" title="%d more spaces"`, left, left)
		}
		if !strings.Contains(nav, title) {
			t.Errorf("%d and %d at %s: the ⋯ isn't %s", c.private, c.made, c.at, title)
		}
		if got := strings.Join(menus, " "); got != c.menus {
			t.Errorf("%d and %d: menus %s, want %s", c.private, c.made, got, c.menus)
		}
	}
}

// A line has the space's name beside its title only where another space
// the user is in has that title; one they aren't in tells nothing by it.
func TestALineHasTheNameWhereTitlesMeet(t *testing.T) {
	t.Parallel()
	wk, get := spaceLines(t)
	gitDoorSpaceFile(t, wk, "beech", "title = Apple tree\nmembers = alice:reads\n")
	gitDoorSpaceFile(t, wk, "cedar", "title = Moonlit quince\nmembers = alice:owns\n") // as bob's hidden gum
	want := spaceLinesPrivate + "Apple tree (apple) · Apple tree (beech) · Moonlit quince · douglas · elm"
	if _, lines := get("alice", "/page/main/index", ""); lines != want {
		t.Errorf("lines %q, want %q", lines, want)
	}
	// An only space too, beside the main one.
	gitDoorSpaceFile(t, wk, "fir", "title = "+people.MainSpaceTitle+"\nmembers = carol:owns\n")
	want = "Private · " + people.MainSpaceTitle + " (fir)"
	if _, lines := get("carol", "/page/main/index", ""); lines != want {
		t.Errorf("an only space's line %q, want %q", lines, want)
	}
}

// The default private space's line is called by its title, as is its row in
// the menu, whose tooltip is the same whatever it is; with its name where
// another space of the user's has that title. A title that can't be read is
// Private, the phone's tab always. No one else's page has it, and a viewer's
// has none of their own.
func TestTheDefaultPrivateSpaceIsCalledByItsTitle(t *testing.T) {
	t.Parallel()
	long := strings.TrimSpace(strings.Repeat("Quillwort ", 7))
	const others = " · Journal p1 · Journal p2 · Journal p3 · Journal p4 · Journal p5 · "
	for _, c := range []struct{ what, home, p1, want, lines string }{
		{"no file", "", "Journal p1", "Private", others},
		{"titled", "title = Quillwort\n", "Journal p1", "Quillwort", others},
		{"a long title", "title = " + long + "\n", "Journal p1", long, others},
		{"another's title", "title = Journal p1\n", "Journal p1", "Journal p1 (home)", strings.Replace(others, "p1", "p1 (p1)", 1)},
		{"another titled Private", "", "Private", "Private (home)", " · Journal p2 · Journal p3 · Journal p4 · Journal p5 · Journal p6 · "},
		{"broken", "title = Quillwort\nwhat\n", "Journal p1", "Private", others},
	} {
		wk, get := spaceLinesAndRoles(t)
		if c.home != "" {
			gitDoorSpaceFile(t, wk, "~alice/home", c.home)
		}
		gitDoorSpaceFile(t, wk, "~alice/p1", "title = "+c.p1+"\n")
		gitDoorSpaceFile(t, wk, "~vera/home", "title = Moonwort\n")
		for _, cookies := range []string{"", "zone-sharing=1"} { // a name shows while sharing, as the other lines'
			page, got := get("alice", "/page/main/index", cookies)
			if !strings.HasPrefix(got, c.want+c.lines) {
				t.Errorf("%s, %q: %s\nwant %s%s…", c.what, cookies, got, c.want, c.lines)
			}
			menu := regexp.MustCompile(`(?s)<div class="spaces-menu [^>]*data-module="private".*?</div>`).FindString(page)
			first := regexp.MustCompile(`(?s)^.*?<a href="/private" role="menuitem" class="default-space" title="Your default private space: only you see it"><svg [^>]*aria-hidden="true">.*?</svg> ([^<]*)</a>`).FindStringSubmatch(menu)
			if first == nil || first[1] != c.want || strings.Count(first[0], "<a ") != 1 || strings.Count(menu, "default-space") != 1 {
				t.Errorf("%s: Private's menu begins with %q, want %q alone marked", c.what, first, c.want)
			}
			_, bar, _ := strings.Cut(page, `<nav class="action-buttons"`)
			if tab := regexp.MustCompile(`(?s)data-module="private".*?<span class="action-label">([^<]*)<`).FindStringSubmatch(bar); tab == nil || tab[1] != "Private" {
				t.Errorf("%s: the phone's tab %q", c.what, tab)
			}
		}
		for who, first := range map[string]string{"bob": "Private · ", "root": "Private", "vera": "elm"} {
			page, got := get(who, "/page/main/index", "")
			if !strings.HasPrefix(got, first) || strings.Contains(page, "Quillwort") || strings.Contains(page, "Moonwort") {
				t.Errorf("%s: %s has %s, or a title not theirs to see", c.what, who, got)
			}
		}
	}
}

// No page names a space its reader isn't in, whatever the cookie says: not a
// hidden one, an archived one, one that doesn't exist or another user's
// private one; a cookie broken or too long is as none.
func TestAPlantedCookieNamesNoSpace(t *testing.T) {
	t.Parallel()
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
		if want := map[string]string{"carol": "Private · fir", "dana": "Private"}[who]; got != want || strings.Contains(page, "gum") || strings.Contains(page, "/groups/apple") || strings.Contains(page, "Apple tree") || strings.Contains(page, "Journal") {
			t.Errorf("%s: %s, want %s, or a space not theirs is on the page", who, got, want)
		}
	}
}

// The view of a place its asker doesn't see gives the sidebar no place to
// mark, a folder's as a page's.
func TestAnUnseenFolderIsNoPlaceOfTheSidebars(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	if want := spaceLinesPrivate + "Journal p6 · douglas · elm · fir"; got != want {
		t.Errorf("%s\nwant %s", got, want)
	}
	nav, _, _ := strings.Cut(page, "<main")
	for _, not := range []string{"/groups/apple", "/groups/beech", "/groups/cedar", "/groups/gum"} {
		if strings.Contains(nav, not) {
			t.Errorf("%s is named", not)
		}
	}
}

// Whose a line is, asked in each view: a space just ended or that just
// dropped its reader is gone from the next one, a viewer has the lines of
// the spaces they are in, an admin none of those they aren't in, and who is
// outside the main space isn't told its title, by a line of theirs either.
func TestALineIsThereForWhoIsInTheSpaceNow(t *testing.T) {
	t.Parallel()
	const apple, cedar = "title = Apple tree\nmembers = ", "title = Merger plans\nmembers = alice:owns\n"
	const rest = spaceLinesPrivate + "beech · cedar · douglas · elm · fir"
	for _, c := range []struct {
		what, who, space, file, want string
		not                          []string
	}{
		{"ended", "alice", "apple", apple + "alice:owns, bob:writes\nended = yes\n", rest, []string{"Apple", "/groups/apple"}},
		{"taken off", "alice", "apple", apple + "bob:owns\n", rest, []string{"Apple", "/groups/apple"}},
		{"a viewer in two", "vera", "apple", apple + "alice:owns, vera:reads\n", "Apple tree · elm", []string{"gum", "quince", "beech", "/groups/fir"}},
		{"an admin outside", "root", "apple", apple + "alice:owns\n", "Private", []string{"/groups/apple", "Apple", "quince", "beech"}},
		{"outside the main space", "alice", "main", "title = Merger plans\nmembers = bob:owns\n", spaceLinesPrivate + "Apple tree · beech · Merger plans · douglas · elm", []string{`module-label">Merger plans (cedar)`}},
	} {
		wk, get := spaceLinesAndRoles(t)
		if _, before := get("alice", "/notes", "zone-recent-spaces=apple"); !strings.HasPrefix(before, spaceLinesPrivate+"Apple tree · ") {
			t.Fatalf("%s: before it %s", c.what, before)
		}
		if c.space == "main" {
			gitDoorSpaceFile(t, wk, "cedar", cedar)
		}
		gitDoorSpaceFile(t, wk, c.space, c.file)
		path := "/page/main/index"
		if c.space == "main" {
			path = "/notes" // no page of the main space is theirs
		}
		page, got := get(c.who, path, "zone-recent-spaces=apple.gum")
		if got != c.want {
			t.Errorf("%s: %s\nwant %s", c.what, got, c.want)
		}
		nav, _, _ := strings.Cut(page, "<main")
		for _, not := range c.not {
			if strings.Contains(nav, not) {
				t.Errorf("%s: %s is around the page", c.what, not)
			}
		}
	}
}

// spaceLinesAndRoles: spaceLines with vera, a viewer in elm, and root, an
// admin in no space.
func spaceLinesAndRoles(t *testing.T) (*wiki.Wiki, func(user, path, cookies string) (page, lines string)) {
	t.Helper()
	wk, get := spaceLines(t)
	s := wk.Store.Settings()
	s.Users["vera"] = &wiki.User{Name: "vera", Role: people.RoleViewer}
	s.Users["root"] = &wiki.User{Name: "root", Role: people.RoleAdmin}
	gitDoorSpaceFile(t, wk, "elm", "members = alice:owns, vera:reads\n")
	return wk, get
}

// A page, a folder or a history address of a space its reader isn't in, or
// that has ended, is as one of a name that doesn't exist: the whole answer,
// a 404 without a sidebar, and the sidebar as it is drawn for the address,
// should an answer there come with one (as sharing mode's Hidden page does):
// the wiki's, as for a page of the main space.
func TestAHiddenSpacesAddressIsAsNoSpaces(t *testing.T) {
	t.Parallel()
	wk, _ := spaceLinesAndRoles(t)
	gitDoorSpaceFile(t, wk, "fir", "title = Shut quince\nmembers = alice:owns, vera:reads\nended = yes\n")
	sv := web(wk)
	h := sv.NewHandler()
	gatesDo(t, h, "GET", "localhost:5000", "/login", nil, nil) // fir's file taken up
	at := func(who, path string) (answer, drawn string) {
		cookies := gateSession(t, wk, who).String() + "; zone-recent-spaces=gum.fir.apple"
		w := gatesDo(t, h, "GET", "localhost:5000", path, http.Header{"Cookie": {cookies}}, nil)
		r := httptest.NewRequest("GET", path, nil)
		r.Host = "localhost:5000"
		r.Header.Set("Cookie", cookies)
		page := httptest.NewRecorder()
		rq := sv.newReq(r)
		rq.User = access.AsUser(who)
		sv.hiddenPageView(page, rq)
		return strconv.Itoa(w.Code) + " " + w.Body.String(), page.Body.String()
	}
	for who, theirs := range map[string]string{"alice": "Apple tree", "vera": "elm", "root": "Private"} {
		_, wikis := at(who, "/page/main/index")
		for _, path := range []string{"/page/NAME/index", "/page/NAME/sub/p", "/history/NAME/index", "/folder/NAME", "/folder/NAME/sub"} {
			answer, drawn := at(who, strings.ReplaceAll(path, "NAME", "nope"))
			if !strings.HasPrefix(answer, "404 ") || !strings.Contains(drawn, `<div class="nav-section"`) || !strings.Contains(drawn, `<span class="module-label">`+theirs+"</span>") {
				t.Errorf("%s at %s of no space: %.40q, or not their sidebar", who, path, answer)
			}
			if drawn != wikis {
				t.Errorf("%s at %s of no space: the sidebar isn't the wiki's", who, path)
			}
			for _, name := range []string{"gum", "fir"} {
				gotAnswer, gotDrawn := at(who, strings.ReplaceAll(path, "NAME", name))
				if gotAnswer != answer {
					t.Errorf("%s at %s of %s: %.40q, want %.40q", who, path, name, gotAnswer, answer)
				}
				if gotDrawn != drawn {
					t.Errorf("%s at %s of %s: the sidebar differs from that of no space", who, path, name)
				}
			}
		}
	}
}

// A visitor's page, of whom no cookie says more, names no space: the wiki alone.
func TestAVisitorsPageNamesNoSpace(t *testing.T) {
	t.Parallel()
	wk, _ := spaceLines(t)
	wikitest.Set(t, &wk.Store.Cfg.Public, store.PublicView)
	header := http.Header{"Cookie": {"zone-recent-spaces=fir.gum"}}
	if body := gatesDo(t, web(wk).NewHandler(), "GET", "localhost:5000", "/page/main/index", header, nil).Body.String(); !strings.Contains(body, `id="the.sidebar"`) ||
		slices.ContainsFunc([]string{"nav-section", "nav-space", "/groups/", "gum"}, func(s string) bool { return strings.Contains(body, s) }) {
		t.Error("a visitor's page names a space, or has no sidebar")
	}
}

// What draws the lines asks the access code alone (whose spaces, where a
// place is, its words) and the store nothing: no page, list or count is
// read for one. They aren't free: MarkLabel gathers the user's
// other spaces anew for each line, and for each private space in its menu.
// The test reads the source, function by function.
func TestTheSpaceLinesAskNothingOfTheStore(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile("sidebar.go")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"addSpaceLines": "Access.SpacesUntold Shared.MayWatch Shared.PinsOf Shared.PinsUnread namePrivate nameSpaces spaceLabels",
		"nameSpaces":    "Access.PlaceAt Access.PlaceCrumb Access.SpaceTip",
		"spaceLabels":   "Access.PlaceAt Access.SpaceLabelTo",
		"namePrivate":   "Access.HomeURL Access.MarkLabel",
		"placeViewed":   "Access.IsQuicknote Access.PlaceIn Access.PlaceOf Access.PrivatePlaces Access.Sees",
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
