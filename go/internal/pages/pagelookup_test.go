package pages

// Content's own tests of what a page field, a new upload's name, Deleted
// Pages and the folder picker answer: FreeUploadName, DeletedTitle,
// NoRestoreWhy, AllSlugs, FolderChoices, PageFromInput. Who is answered
// what is asserted both ways: who may, and who is told nothing.

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/shared"
)

// An upload that asks nobody takes the next free name in its place's
// uploads, never a file's there; another place's file of that name is no
// clash.
func TestFreeUploadNameNeverTakesAFilesName(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	main, dev := cn.PlaceOf("main/x"), cn.PlaceOf(layouttest.Space("dev", "x"))
	put := func(folder, name string) { // a file in the uploads of the place whose folder is folder
		t.Helper()
		accesstest.ByHand(t, cn.Access, layouttest.Uploads(folder, name), storeText("x"))
	}
	if got, _ := cn.freeUploadName(main, "deck.pdf"); got != "deck.pdf" {
		t.Errorf("nothing there: %q", got)
	}
	put(layouttest.Main, "deck.pdf")
	if got, _ := cn.freeUploadName(main, "deck.pdf"); got != "deck-2.pdf" {
		t.Errorf("deck.pdf there: %q", got)
	}
	put(layouttest.Main, "deck-2.pdf")
	if got, _ := cn.freeUploadName(main, "deck.pdf"); got != "deck-3.pdf" {
		t.Errorf("deck.pdf and deck-2.pdf there: %q", got)
	}
	put(layouttest.Main, "README")
	if got, _ := cn.freeUploadName(main, "README"); got != "README-2" {
		t.Errorf("a name without an extension: %q", got)
	}
	if got, _ := cn.freeUploadName(dev, "deck.pdf"); got != "deck.pdf" {
		t.Errorf("dev's uploads, the main space's deck.pdf aside: %q", got)
	}
	put(layouttest.Space("dev"), "deck.pdf")
	if got, _ := cn.freeUploadName(dev, "deck.pdf"); got != "deck-2.pdf" {
		t.Errorf("dev's own deck.pdf there: %q", got)
	}
}

// A deleted page's title is read from its last version only for who the
// history gives that version; anyone else is told the name alone.
func TestDeletedTitleIsReadOnlyForWhoSeesThatVersion(t *testing.T) {
	t.Parallel()
	cn := moveHistoryContent(t)
	last := moveCommitText(t, cn, "alice", layouttest.Space("dev", "memo.md"), "# The secret plan\n\nText.\n", "Memo")
	x3Delete(t, cn, "alice", "Delete memo", layouttest.Space("dev", "memo.md"))
	for user, want := range map[string]string{
		"alice": "The secret plan",
		"carol": "The secret plan",
		"bob":   mdtext.SlugDisplayName(layouttest.Space("dev", "memo")),
	} {
		if got := cn.DeletedTitle(access.AsUser(user), last, layouttest.Space("dev", "memo")); got != want {
			t.Errorf("%s: %q, want %q", user, got, want)
		}
	}
	if strings.Contains(mdtext.SlugDisplayName(layouttest.Space("dev", "memo")), "secret") {
		t.Fatal("the name itself tells the title: the test tells nothing")
	}
}

// Restore is offered to who writes in the page's place; who reads it alone,
// or isn't in it, is told why not.
func TestNoRestoreWhyGoesByWhoWritesThere(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	for _, c := range []struct {
		user, slug string
		may        bool
	}{
		{"alice", layouttest.Space("dev", "x"), true},
		{"carol", layouttest.Space("dev", "x"), true},
		{"alice", layouttest.Own("alice", "x"), true},
		{"erin", "main/x", true},
		{"vera", layouttest.Space("dev", "x"), false}, // a viewer reads dev alone
		{"bob", layouttest.Space("dev", "x"), false},  // not in dev
		{"carol", layouttest.Space("owned", "x"), false},
		{"bob", layouttest.Own("alice", "x"), false},
	} {
		why := cn.NoRestoreWhy(access.AsUser(c.user), c.slug)
		if (why == "") != c.may {
			t.Errorf("%s at %s: %q; may restore: %v", c.user, c.slug, why, c.may)
		}
	}
}

// Every page's slug, sorted, private pages and pages not for sharing too:
// what decides who sees which is the caller's.
func TestAllSlugsAreEveryPageSorted(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/b/c": "# C\n", "main/a": "# A\n", "main/secret/d": "# D\n", layouttest.Own("alice", "p"): "# P\n"})
	accesstest.Users(t, cn.Access, "alice")
	got := must(cn.AllSlugs(nil))
	if !slices.IsSorted(got) {
		t.Errorf("not sorted: %v", got)
	}
	for _, s := range []string{"main/a", "main/b/c", "main/secret/d", layouttest.Own("alice", "p")} {
		if !slices.Contains(got, s) {
			t.Errorf("%s missing from %v", s, got)
		}
	}
	if slices.Contains(got, "b") {
		t.Errorf("a folder among the pages: %v", got)
	}
}

// The folder picker offers the folders where the user may put a page:
// their own place first, named, then the wiki's; never a space they read
// alone or aren't in, nor spaces/ itself, and in sharing mode no folder of a
// page not for sharing.
func TestFolderChoicesAreWhereTheUserWrites(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "shelf", "members = alice:owns, erin:reads\n")
	accesstest.WriteSpace(t, cn.Access, "~alice/home", "title = Work\n")
	accesstest.WriteSpace(t, cn.Access, "~alice/job", "title = Work\n")
	accesstest.WritePages(t, cn.Access, "main/notes/a", "main/secret/b", layouttest.Space("dev", "sub/c"), layouttest.Space("shelf", "d"))
	paths := func(user string, sharing bool) []string {
		var out []string
		for _, c := range cn.FolderChoices(&shared.Req{User: access.AsUser(user), Sharing: sharing}) {
			out = append(out, c.Path)
		}
		return out
	}
	alice := paths("alice", false)
	for _, f := range []string{layouttest.Own("alice"), layouttest.Space("dev"), layouttest.Space("dev", "sub"), layouttest.Space("ops"), layouttest.Space("owned"), layouttest.Space("written"), layouttest.Space("shelf"), "main/notes", "main/secret"} {
		if !slices.Contains(alice, f) {
			t.Errorf("alice: %s missing from %v", f, alice)
		}
	}
	for _, f := range []string{layouttest.Space("far"), layouttest.Space("nobody"), "spaces", layouttest.Own("bob")} {
		if slices.Contains(alice, f) {
			t.Errorf("alice is offered %s: %v", f, alice)
		}
	}
	if i, j := slices.Index(alice, layouttest.Own("alice")), slices.Index(alice, "main/notes"); i < 0 || j < 0 || i > j {
		t.Errorf("alice's own folder isn't before the wiki's: %v", alice)
	}
	for _, c := range cn.FolderChoices(&shared.Req{User: access.AsUser("alice")}) {
		if c.Path == layouttest.Own("alice") && c.Label != "🔒 Work (home)" {
			t.Errorf("alice's own folder is offered as %q", c.Label)
		}
	}
	if vera := paths("vera", false); len(vera) != 0 {
		t.Errorf("vera, a viewer, writes nowhere but is offered %v", vera)
	}
	if !cn.CanSee(access.AsUser("erin"), layouttest.Space("shelf", "d")) {
		t.Fatal("erin doesn't read shelf: the row below tells nothing")
	}
	if erin := paths("erin", false); slices.Contains(erin, layouttest.Space("dev")) || slices.Contains(erin, layouttest.Space("shelf")) || !slices.Contains(erin, "main/notes") {
		t.Errorf("erin (reads shelf alone): %v", erin)
	}
	if bob := paths("bob", false); slices.Contains(bob, layouttest.Space("dev")) || !slices.Contains(bob, layouttest.Space("far")) {
		t.Errorf("bob (ops, far): %v", bob)
	}
	if shared := paths("alice", true); slices.Contains(shared, "main/secret") || !slices.Contains(shared, "main/notes") {
		t.Errorf("alice in sharing mode: %v", shared)
	}
}

// A page field takes a slug, /page/<slug> (its #anchor dropped) or a page's
// name; a page that is there by the text as given is that page.
func TestPageFromInputTakesASlugAnAddressOrAName(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/notes/Odd Name": "# O\n", "main/notes/plan": "# P\n"})
	for in, want := range map[string]string{
		"main/notes/plan":               "main/notes/plan",
		" /page/main/notes/plan#later ": "main/notes/plan",
		"/page/main/notes/plan/":        "main/notes/plan",
		"main/notes/Odd Name":           "main/notes/Odd Name",
		"Notes/New Page":                mdtext.ToSlug("Notes/New Page"),
		"":                              "",
		"#only":                         "",
	} {
		if got := cn.PageFromInput(access.AsUser(""), in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
