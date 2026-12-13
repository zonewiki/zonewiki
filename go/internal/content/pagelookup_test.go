package content

// Content's own tests of what a page field, a new upload's name, Deleted
// Pages and the folder picker answer: FreeUploadName, DeletedTitle,
// NoRestoreWhy, AllSlugs, FolderChoices, PageFromInput. Who is answered
// what is asserted both ways: who may, and who is told nothing.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
)

// An upload that asks nobody takes the next free name in its place's
// uploads, never a file's there; another place's file of that name is no
// clash.
func TestFreeUploadNameNeverTakesAFilesName(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	main, dev := cn.PlaceOf("x"), cn.PlaceOf("spaces/dev/x")
	put := func(dir, name string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := cn.freeUploadName(main, "deck.pdf"); got != "deck.pdf" {
		t.Errorf("nothing there: %q", got)
	}
	put(cn.uploadDir(main), "deck.pdf")
	if got, _ := cn.freeUploadName(main, "deck.pdf"); got != "deck-2.pdf" {
		t.Errorf("deck.pdf there: %q", got)
	}
	put(cn.uploadDir(main), "deck-2.pdf")
	if got, _ := cn.freeUploadName(main, "deck.pdf"); got != "deck-3.pdf" {
		t.Errorf("deck.pdf and deck-2.pdf there: %q", got)
	}
	put(cn.uploadDir(main), "README")
	if got, _ := cn.freeUploadName(main, "README"); got != "README-2" {
		t.Errorf("a name without an extension: %q", got)
	}
	if got, _ := cn.freeUploadName(dev, "deck.pdf"); got != "deck.pdf" {
		t.Errorf("dev's uploads, the main space's deck.pdf aside: %q", got)
	}
	put(cn.uploadDir(dev), "deck.pdf")
	if got, _ := cn.freeUploadName(dev, "deck.pdf"); got != "deck-2.pdf" {
		t.Errorf("dev's own deck.pdf there: %q", got)
	}
}

// A deleted page's title is read from its last version only for who the
// history gives that version; anyone else is told the name alone.
func TestDeletedTitleIsReadOnlyForWhoSeesThatVersion(t *testing.T) {
	t.Parallel()
	cn := moveHistoryContent(t)
	last := moveCommitText(t, cn, "alice", "spaces/dev/memo.md", "# The secret plan\n\nText.\n", "Memo")
	if err := os.Remove(filepath.Join(cn.Cfg.Data, "spaces/dev/memo.md")); err != nil {
		t.Fatal(err)
	}
	if err := cn.GitCommit("alice", "Delete memo", filepath.Join(cn.Cfg.Data, "spaces/dev/memo.md")); err != nil {
		t.Fatal(err)
	}
	for user, want := range map[string]string{
		"alice": "The secret plan",
		"carol": "The secret plan",
		"bob":   mdtext.SlugDisplayName("spaces/dev/memo"),
	} {
		if got := cn.DeletedTitle(access.AsUser(user), last, "spaces/dev/memo"); got != want {
			t.Errorf("%s: %q, want %q", user, got, want)
		}
	}
	if strings.Contains(mdtext.SlugDisplayName("spaces/dev/memo"), "secret") {
		t.Fatal("the name itself tells the title: the test tells nothing")
	}
}

// Restore is offered to who writes in the page's place; who reads it alone,
// or isn't in it, is told why not.
func TestNoRestoreWhyGoesByWhoWritesThere(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	for _, c := range []struct {
		user, slug string
		may        bool
	}{
		{"alice", "spaces/dev/x", true},
		{"carol", "spaces/dev/x", true},
		{"alice", "spaces/~/alice/x", true},
		{"erin", "x", true},
		{"vera", "spaces/dev/x", false}, // a viewer reads dev alone
		{"bob", "spaces/dev/x", false},  // not in dev
		{"carol", "spaces/owned/x", false},
		{"bob", "spaces/~/alice/x", false},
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
	cn := testContent(t, map[string]string{"b/c": "# C\n", "a": "# A\n", "secret/d": "# D\n", "spaces/~/alice/p": "# P\n"})
	got := cn.AllSlugs()
	if !slices.IsSorted(got) {
		t.Errorf("not sorted: %v", got)
	}
	for _, s := range []string{"a", "b/c", "secret/d", "spaces/~/alice/p"} {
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
	cn := moveWiki(t)
	writeSpace(t, cn, "shelf", "members = alice:owns, erin:reads\n")
	writePages(t, cn, "notes/a", "secret/b", "spaces/dev/sub/c", "spaces/shelf/d")
	paths := func(user string, sharing bool) []string {
		var out []string
		for _, c := range cn.FolderChoices(&Req{User: access.AsUser(user), Sharing: sharing}) {
			out = append(out, c.Path)
		}
		return out
	}
	alice := paths("alice", false)
	for _, f := range []string{"spaces/~/alice", "spaces/dev", "spaces/dev/sub", "spaces/ops", "spaces/owned", "spaces/written", "spaces/shelf", "notes", "secret"} {
		if !slices.Contains(alice, f) {
			t.Errorf("alice: %s missing from %v", f, alice)
		}
	}
	for _, f := range []string{"spaces/far", "spaces/nobody", "spaces", "spaces/~/bob"} {
		if slices.Contains(alice, f) {
			t.Errorf("alice is offered %s: %v", f, alice)
		}
	}
	if i, j := slices.Index(alice, "spaces/~/alice"), slices.Index(alice, "notes"); i < 0 || j < 0 || i > j {
		t.Errorf("alice's own folder isn't before the wiki's: %v", alice)
	}
	for _, c := range cn.FolderChoices(&Req{User: access.AsUser("alice")}) {
		if c.Path == "spaces/~/alice" && c.Label == "" {
			t.Error("alice's own folder is offered unnamed")
		}
	}
	if vera := paths("vera", false); len(vera) != 0 {
		t.Errorf("vera, a viewer, writes nowhere but is offered %v", vera)
	}
	if !cn.CanSee(access.AsUser("erin"), "spaces/shelf/d") {
		t.Fatal("erin doesn't read shelf: the row below tells nothing")
	}
	if erin := paths("erin", false); slices.Contains(erin, "spaces/dev") || slices.Contains(erin, "spaces/shelf") || !slices.Contains(erin, "notes") {
		t.Errorf("erin (reads shelf alone): %v", erin)
	}
	if bob := paths("bob", false); slices.Contains(bob, "spaces/dev") || !slices.Contains(bob, "spaces/far") {
		t.Errorf("bob (ops, far): %v", bob)
	}
	if shared := paths("alice", true); slices.Contains(shared, "secret") || !slices.Contains(shared, "notes") {
		t.Errorf("alice in sharing mode: %v", shared)
	}
}

// A page field takes a slug, /page/<slug> (its #anchor dropped) or a page's
// name; a page that is there by the text as given is that page.
func TestPageFromInputTakesASlugAnAddressOrAName(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{"notes/Odd Name": "# O\n", "notes/plan": "# P\n"})
	for in, want := range map[string]string{
		"notes/plan":               "notes/plan",
		" /page/notes/plan#later ": "notes/plan",
		"/page/notes/plan/":        "notes/plan",
		"notes/Odd Name":           "notes/Odd Name",
		"Notes/New Page":           mdtext.ToSlug("Notes/New Page"),
		"":                         "",
		"#only":                    "",
	} {
		if got := cn.PageFromInput(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
