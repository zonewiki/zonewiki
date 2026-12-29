package access

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/textsearch"
)

// A private space whose title is the personal space's, another private
// space's, a made space's the user is in or the main space's is said with
// its name too, as made spaces of one title are; elsewhere by its title. One
// titled Private has its name whatever the personal space is called. So
// is the personal space, whose name is home and whose row above a page says
// Private whatever its title.
func TestThePrivateMarkTellsSpacesOfOneTitleApart(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	writeSpace(t, ac, "~alice/work", "title = private\n")
	writeSpace(t, ac, "~alice/a", "title = Notes\n")
	writeSpace(t, ac, "~alice/b", "title = notes\n")
	writeSpace(t, ac, "~alice/c", "title = Wiki\n")
	writeSpace(t, ac, "~alice/d", "title = Team\n")
	writeSpace(t, ac, "~alice/e", "title = Alone\n")
	writeSpace(t, ac, "dev", "title = team\nmembers = alice\n")
	for slug, want := range map[string]string{
		"~/alice/work/x": "private (work)",
		"~/alice/a/x":    "Notes (a)",
		"~/alice/b/x":    "notes (b)",
		"~/alice/c/x":    "Wiki (c)",
		"~/alice/d/x":    "Team (d)",
		"~/alice/e/x":    "Alone",
		"dev/x":          "team (dev)",
	} {
		if got := ac.PageMark(slug, AsUser("alice")).Label; got != want {
			t.Errorf("%s: %q, want %q", slug, got, want)
		}
		if got, _ := ac.PlaceCrumb(ac.PlaceOf(slug), AsUser("alice")); got.Label != want {
			t.Errorf("the crumb of %s: %q, want %q", slug, got.Label, want)
		}
	}
	for title, want := range map[string]map[string]string{
		"":      {"home": "Private (home)", "work": "private (work)"},
		"wiki":  {"home": "wiki (home)", "work": "private (work)"},
		"TEAM":  {"home": "TEAM (home)", "d": "Team (d)"},
		"Alone": {"home": "Alone (home)", "e": "Alone (e)"},
		"Den":   {"home": "Den", "work": "private (work)", "e": "Alone"},
	} {
		writeSpace(t, ac, "~alice/home", "title = "+title+"\n")
		for name, want := range want {
			p := ac.PlaceOf("~/alice/" + name + "/x")
			crumb, _ := ac.PlaceCrumb(p, AsUser("alice"))
			offered, sign := ac.OfferedTitle(p, AsUser("alice"))
			if folder := ac.FolderLabel(p, p.LinkedFolder(), AsUser("alice")); crumb.Label != want || offered != want || sign != "private" || folder != want {
				t.Errorf("home titled %q, %s: crumb %q, offered %q with the sign %q, its folder %q, want %q", title, name, crumb.Label, offered, sign, folder, want)
			}
		}
		if got := ac.PageMark("~/alice/home/x", AsUser("alice")); got != (Mark{Label: want["home"], Href: "/private", Title: "Private: only you see this page"}) {
			t.Errorf("home titled %q: its page's mark %+v", title, got)
		}
	}
	// A connection without Private isn't told by dev's label that a private
	// space has its title.
	writeSpace(t, ac, "~alice/home", "title = Team\n")
	if got := ac.MarkLabel(ac.PlaceOf("dev/x"), Asker{Name: "alice", NoPrivate: true}); got != "team" {
		t.Errorf("dev, to a connection without Private: %q", got)
	}
	// Nor is one not given a made space told by the home's that it has its title.
	writeSpace(t, ac, "ops", "title = Den\nmembers = alice\n")
	writeSpace(t, ac, "~alice/home", "title = Den\n")
	for want, user := range map[string]Asker{"Den (home)": AsUser("alice"), "Den": {Name: "alice", OnlySpaces: true, Spaces: []string{"main"}}} {
		if got := ac.MarkLabel(ac.PlaceOf("~/alice/home/x"), user); got != want {
			t.Errorf("home, to %+v: %q, want %q", user, got, want)
		}
	}
}

// A made space whose list so far takes in only the asker keeps 👥, its
// tooltip saying "only you so far": worked out from who the list takes
// in, a group of one too; a list that takes in someone else, or that
// can't be read, says who sees as before.
func TestAMadeSpaceOfOneSaysOnlyYouSoFar(t *testing.T) {
	// Not parallel: plaintest.StderrOf swaps the process's standard error.
	ac := spacesWiki(t)
	withGroups(t, ac, map[string][]string{"me": {"alice"}}, "alice", "bob")
	writeSpace(t, ac, "solo", "title = Recipes\nmembers = alice:owns\n")
	writeSpace(t, ac, "mine", "members = @me, alice:owns\n")
	writeSpace(t, ac, "two", "members = alice:owns, bob\n")
	plaintest.StderrOf(t, func() { writeSpace(t, ac, "lost", "members alice\n") })
	for slug, want := range map[string]Mark{
		"solo/x": {Label: "Recipes", Href: "/groups/solo", Title: "Recipes: only you so far"},
		"mine/x": {Label: "mine", Href: "/groups/mine", Title: "mine: only you so far"},
		"two/x":  {Label: "two", Href: "/groups/two", Title: "two: alice and bob see this page"},
		"lost/x": {Label: "lost", Href: "/groups/lost", Title: "lost: nobody sees this page"},
	} {
		if got := ac.pageMark(slug, AsUser("alice")); got != want {
			t.Errorf("%s: %+v, want %+v", slug, got, want)
		}
	}
}

// in:private names every private space of the asker, in:private/<name>
// one of them: a page of a private space is kept in private/<name>, one of
// the personal space in private.
func TestInPrivateNamesThePrivateSpaces(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	journal, personal := PlaceName(ac.PlaceOf("~/alice/journal/x")), PlaceName(ac.PlaceOf("~/alice/home/x"))
	if journal != "private/journal" || personal != "private" {
		t.Fatalf("named %q and %q", journal, personal)
	}
	for _, c := range []struct {
		query          string
		journal, other bool
	}{
		{"in:private", true, true},
		{"in:private/journal", true, false},
		{"in:Private/Journal", true, false},
		{"in:private/papers", false, false},
		{"-in:private", false, false},
		{"-in:private/journal", false, true},
		{"in:main", false, false},
	} {
		q := textsearch.ParseQuery(c.query)
		if got := [2]bool{q.AcceptsWhere(textsearch.KindPage, journal, ""), q.AcceptsWhere(textsearch.KindPage, personal, "")}; got != [2]bool{c.journal, c.other} {
			t.Errorf("%s: %v, want %v", c.query, got, [2]bool{c.journal, c.other})
		}
	}
}

// No title makes two spaces show one label: a title that is another
// space's title and name ("X (b)") is said with its own name too, whatever
// the personal space is called.
func TestNoTitleMakesTwoSpacesShowOneLabel(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	writeSpace(t, ac, "~alice/a", "title = X (b)\n")
	writeSpace(t, ac, "~alice/b", "title = X\n")
	writeSpace(t, ac, "~alice/c", "title = x\n")
	writeSpace(t, ac, "~alice/d", "title = X (home)\n")
	writeSpace(t, ac, "dev", "title = X (c)\nmembers = alice\n")
	for _, home := range []string{"", "X", "X (b)", "x (C)", "X (home)", "dev", "Wiki"} {
		writeSpace(t, ac, "~alice/home", "title = "+home+"\n")
		labels, offered := map[string]string{}, map[string]string{}
		for _, slug := range []string{"~/alice/home/x", "~/alice/a/x", "~/alice/b/x", "~/alice/c/x", "~/alice/d/x", "dev/x", "main/x"} {
			title, _ := ac.OfferedTitle(ac.PlaceOf(slug), AsUser("alice"))
			for label, seen := range map[string]map[string]string{ac.MarkLabel(ac.PlaceOf(slug), AsUser("alice")): labels, title: offered} {
				label = strings.ToLower(label)
				if other, ok := seen[label]; ok {
					t.Errorf("home titled %q: %s and %s both show %q", home, other, slug, label)
				}
				seen[label] = slug
			}
		}
	}
}

// The main space's title counts among the titles a label is told apart from
// only for who is in it: with a space of the same title someone outside it
// would learn that it is right. So for one its list leaves out, with it off
// for all but its owners, through a connection not given it, and where its
// file can't be read or isn't there, which takes in no one.
func TestALabelTellsTheMainSpacesTitleToItsPeopleOnly(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	writeSpace(t, ac, "plans", "title = Merger plans\nmembers = alice, bob, dana\n")
	for _, who := range []string{"alice", "bob", "dana"} {
		writeSpace(t, ac, "~"+who+"/own", "title = merger Plans\n")
	}
	alice, bob, dana := AsUser("alice"), AsUser("bob"), AsUser("dana")
	for _, c := range []struct {
		main string
		user Asker
		in   bool
	}{
		{"title = Merger plans\nmembers = everyone, admins:owns\n", bob, true},
		{"title = Merger plans\nmembers = @dev, admins:owns\n", alice, true},
		{"title = Merger plans\nmembers = @dev, admins:owns\n", bob, false},
		{"title = Merger plans\nmembers = admins:owns\n", dana, true},
		{"title = Merger plans\nmembers = admins:owns\n", alice, false},
		{"title = Merger plans\nmembers = everyone, admins:owns\n", bob.WithSpaces([]string{"plans"}), false},
		{"title = Merger plans\nmembers = everyone\nmembers = what is this\n", bob, false},
	} {
		writeSpace(t, ac, place.MainSpaceFile, c.main)
		if got := ac.Sees(place.Everyone(), c.user); got != c.in {
			t.Fatalf("%q: %s is in the main space: %v", c.main, c.user.Name, got)
		}
		// Each space asked while the other isn't there: they have one title.
		for slug, other := range map[string]string{"plans/x": "~" + c.user.Name + "/own", "~/" + c.user.Name + "/own/x": "plans"} {
			text, err := os.ReadFile(ac.StatePath(people.SpaceFilesDir, other))
			if err != nil {
				t.Fatal(err)
			}
			_, members, _ := strings.Cut(string(text), "\n")
			writeSpace(t, ac, other, "title = Other\n"+members)
			p := ac.PlaceOf(slug)
			want := ac.SpaceTitle(p)
			if c.in {
				want = ac.namedLabel(p)
			}
			crumb, _ := ac.PlaceCrumb(p, c.user)
			if got := ac.MarkLabel(p, c.user); got != want || ac.PageMark(slug, c.user).Label != want || ac.Sees(p, c.user) && crumb.Label != want {
				t.Errorf("main %q, %s at %s: label %q, mark %q, crumb %q, want %q", c.main, c.user.Name, slug, got, ac.PageMark(slug, c.user).Label, crumb.Label, want)
			}
			writeSpace(t, ac, other, string(text))
		}
	}
	// Without its file it is called Wiki, and is no one's.
	if err := os.Remove(ac.StatePath(people.SpaceFilesDir, place.MainSpaceFile)); err != nil {
		t.Fatal(err)
	}
	writeSpace(t, ac, "plans", "title = Wiki\nmembers = bob\n")
	if got := ac.MarkLabel(ac.PlaceOf("plans/x"), bob); ac.Sees(place.Everyone(), bob) || got != "Wiki" {
		t.Errorf("without the main space's file: %q", got)
	}
}
