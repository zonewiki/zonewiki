package access

import (
	"strings"
	"testing"

	"zonewiki/internal/textsearch"
)

// A private space whose title is the personal space's, another private
// space's, a made space's the user is in or the main space's is said with
// its name too, as made spaces of one title are; elsewhere by its title.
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
		"spaces/~/alice/work/x": "private (work)",
		"spaces/~/alice/a/x":    "Notes (a)",
		"spaces/~/alice/b/x":    "notes (b)",
		"spaces/~/alice/c/x":    "Wiki (c)",
		"spaces/~/alice/d/x":    "Team (d)",
		"spaces/~/alice/e/x":    "Alone",
		"spaces/dev/x":          "team (dev)",
	} {
		if got := ac.PageMark(slug, AsUser("alice")).Label; got != want {
			t.Errorf("%s: %q, want %q", slug, got, want)
		}
		if got, _ := ac.PlaceCrumb(ac.PlaceOf(slug), AsUser("alice")); got.Label[len("🔒 "):] != want && got.Label[len("👥 "):] != want {
			t.Errorf("the crumb of %s: %q, want %q", slug, got.Label, want)
		}
	}
}

// A made space whose list so far takes in only the asker keeps 👥, its
// tooltip saying "only you so far": worked out from who the list takes
// in, a group of one too; a list that takes in someone else, or that
// can't be read, says who sees as before.
func TestAMadeSpaceOfOneSaysOnlyYouSoFar(t *testing.T) {
	// Not parallel: stderrOf swaps the process's standard error.
	ac := spacesWiki(t)
	withGroups(t, ac, map[string][]string{"me": {"alice"}}, "alice", "bob")
	writeSpace(t, ac, "solo", "title = Recipes\nmembers = alice:owns\n")
	writeSpace(t, ac, "mine", "members = @me, alice:owns\n")
	writeSpace(t, ac, "two", "members = alice:owns, bob\n")
	stderrOf(t, func() { writeSpace(t, ac, "lost", "members alice\n") })
	for slug, want := range map[string]Mark{
		"spaces/solo/x": {Label: "Recipes", Href: "/groups/solo", Title: "Recipes: only you so far"},
		"spaces/mine/x": {Label: "mine", Href: "/groups/mine", Title: "mine: only you so far"},
		"spaces/two/x":  {Label: "two", Href: "/groups/two", Title: "two: alice and bob see this page"},
		"spaces/lost/x": {Label: "lost", Href: "/groups/lost", Title: "lost: nobody sees this page"},
	} {
		if got := ac.PageMark(slug, AsUser("alice")); got != want {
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
	journal, personal := PlaceName(ac.PlaceOf("spaces/~/alice/journal/x")), PlaceName(ac.PlaceOf("spaces/~/alice/x"))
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
// space's title and name ("X (b)") is said with its own name too.
func TestNoTitleMakesTwoSpacesShowOneLabel(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	writeSpace(t, ac, "~alice/a", "title = X (b)\n")
	writeSpace(t, ac, "~alice/b", "title = X\n")
	writeSpace(t, ac, "~alice/c", "title = x\n")
	writeSpace(t, ac, "dev", "title = X (c)\nmembers = alice\n")
	labels := map[string]string{}
	for _, slug := range []string{"spaces/~/alice/a/x", "spaces/~/alice/b/x", "spaces/~/alice/c/x", "spaces/dev/x"} {
		label := strings.ToLower(ac.PageMark(slug, AsUser("alice")).Label)
		if other, ok := labels[label]; ok {
			t.Errorf("%s and %s both show %q", other, slug, label)
		}
		labels[label] = slug
	}
}
