package wiki

import (
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/textsearch"
)

// A page of a private space is marked 🔒 and its space's title, from its
// file (the name where the file has none), leading to its home; its crumb,
// its folder's label, Move folder… and Share… say the same. The personal
// space keeps its lock alone (no mark: the page view draws it) and its
// crumb 🔒 Private.
func TestAPrivateSpaceIsMarkedByItsTitle(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/journal", "title = My <b>journal</b>\n")
	writeSpace(t, wk, "~alice/papers", "members = bob\n")
	alice := AsUser("alice")
	journal, _ := wk.PlaceAt("spaces/~/alice/journal")
	want := Mark{Label: "My <b>journal</b>", Href: "/page/spaces/~/alice/journal/index", Title: "My <b>journal</b>: only you see this page"}
	if got := wk.PageMark("spaces/~/alice/journal/x", alice); got != want {
		t.Errorf("the mark: %+v, want %+v", got, want)
	}
	if got := wk.PageMark("spaces/~/alice/papers/x", alice).Label; got != "papers" {
		t.Errorf("a space without a title: %q", got)
	}
	if got := wk.PageMark("spaces/~/alice/x", alice); got != (Mark{}) {
		t.Errorf("the personal space: %+v", got)
	}
	for _, c := range []struct{ slug, want string }{{"spaces/~/alice/journal/x", "🔒 My <b>journal</b>"}, {"spaces/~/alice/x", "🔒 Private"}} {
		if got, _ := wk.PlaceCrumb(wk.PlaceOf(c.slug), alice); got.Label != c.want {
			t.Errorf("the crumb of %s: %q, want %q", c.slug, got.Label, c.want)
		}
	}
	if got := wk.FolderLabel(journal, "spaces/~/alice/journal/notes"); got != "🔒 My <b>journal</b>/notes" {
		t.Errorf("its folder's label: %q", got)
	}
	if !slices.Contains(wk.FolderTargets(alice), FolderTarget{Folder: "spaces/~/alice/journal", Title: "🔒 My <b>journal</b>"}) {
		t.Errorf("Move folder… offers %+v", wk.FolderTargets(alice))
	}
	writePages(t, wk, "spaces/~/alice/plan")
	var titles []string
	for _, tg := range wk.ShareTargets(alice, "spaces/~/alice/plan") {
		titles = append(titles, tg.Title)
	}
	if !slices.Contains(titles, "🔒 My <b>journal</b>") || !slices.Contains(titles, "🔒 papers") {
		t.Errorf("Share… offers %q", titles)
	}
}

// A private space whose title is the personal space's, another private
// space's, a made space's the user is in or the main space's is said with
// its name too, as made spaces of one title are; elsewhere by its title.
func TestThePrivateMarkTellsSpacesOfOneTitleApart(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/work", "title = private\n")
	writeSpace(t, wk, "~alice/a", "title = Notes\n")
	writeSpace(t, wk, "~alice/b", "title = notes\n")
	writeSpace(t, wk, "~alice/c", "title = Wiki\n")
	writeSpace(t, wk, "~alice/d", "title = Team\n")
	writeSpace(t, wk, "~alice/e", "title = Alone\n")
	writeSpace(t, wk, "dev", "title = team\nmembers = alice\n")
	for slug, want := range map[string]string{
		"spaces/~/alice/work/x": "private (work)",
		"spaces/~/alice/a/x":    "Notes (a)",
		"spaces/~/alice/b/x":    "notes (b)",
		"spaces/~/alice/c/x":    "Wiki (c)",
		"spaces/~/alice/d/x":    "Team (d)",
		"spaces/~/alice/e/x":    "Alone",
		"spaces/dev/x":          "team (dev)",
	} {
		if got := wk.PageMark(slug, AsUser("alice")).Label; got != want {
			t.Errorf("%s: %q, want %q", slug, got, want)
		}
		if got, _ := wk.PlaceCrumb(wk.PlaceOf(slug), AsUser("alice")); got.Label[len("🔒 "):] != want && got.Label[len("👥 "):] != want {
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
	wk := spacesWiki(t)
	withGroups(t, wk, map[string][]string{"me": {"alice"}}, "alice", "bob")
	writeSpace(t, wk, "solo", "title = Recipes\nmembers = alice:owns\n")
	writeSpace(t, wk, "mine", "members = @me, alice:owns\n")
	writeSpace(t, wk, "two", "members = alice:owns, bob\n")
	stderrOf(t, func() { writeSpace(t, wk, "lost", "members alice\n") })
	for slug, want := range map[string]Mark{
		"spaces/solo/x": {Label: "Recipes", Href: "/groups/solo", Title: "Recipes: only you so far"},
		"spaces/mine/x": {Label: "mine", Href: "/groups/mine", Title: "mine: only you so far"},
		"spaces/two/x":  {Label: "two", Href: "/groups/two", Title: "two: alice and bob see this page"},
		"spaces/lost/x": {Label: "lost", Href: "/groups/lost", Title: "lost: nobody sees this page"},
	} {
		if got := wk.PageMark(slug, AsUser("alice")); got != want {
			t.Errorf("%s: %+v, want %+v", slug, got, want)
		}
	}
}

// in:private names every private space of the asker, in:private/<name>
// one of them: a page of a private space is kept in private/<name>, one of
// the personal space in private.
func TestInPrivateNamesThePrivateSpaces(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	journal, personal := PlaceName(wk.PlaceOf("spaces/~/alice/journal/x")), PlaceName(wk.PlaceOf("spaces/~/alice/x"))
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
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/a", "title = X (b)\n")
	writeSpace(t, wk, "~alice/b", "title = X\n")
	writeSpace(t, wk, "~alice/c", "title = x\n")
	writeSpace(t, wk, "dev", "title = X (c)\nmembers = alice\n")
	labels := map[string]string{}
	for _, slug := range []string{"spaces/~/alice/a/x", "spaces/~/alice/b/x", "spaces/~/alice/c/x", "spaces/dev/x"} {
		label := strings.ToLower(wk.PageMark(slug, AsUser("alice")).Label)
		if other, ok := labels[label]; ok {
			t.Errorf("%s and %s both show %q", other, slug, label)
		}
		labels[label] = slug
	}
}
