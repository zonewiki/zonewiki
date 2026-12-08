package wiki_test

import (
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// PageSeenBy and PageMark, which say a page's place by its slug, for each
// kind of place and spelling, with users and without.
func TestWhoSeesAPageInWords(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	slugs := []string{"notes/x", "index", "spaces/~/alice/x", "spaces/~/alice/index", "Spaces/~/Alice/x", "spaces/~/bob/../alice/x",
		"spaces/~/bob/x", "spaces/~/zed/x", "spaces/~/x", "private", "spaces/dev/x", "spaces/dev/index", "Spaces/Dev/x",
		"spaces/ops/../dev/x", "spaces/ops/x", "spaces/nobody/x", "spaces/Not_A_Group/x", "spaces/x", "groups", "spaces/alice/x",
		"private/alice/x", "groups/dev/x",
		"_tasks/files/t1/_assets/a.png"}
	for _, slug := range slugs {
		if seen, title := wk.PageSeenBy(slug), wk.PageMark(slug, wiki.AsUser("alice")).Title; seen != "" || title != "" {
			t.Errorf("without users, %s: %q, %q", slug, seen, title)
		}
	}

	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:ops", "carol:dev")
	const alices, devs = "\nseen by: only alice (a private page, in spaces/~/alice/)",
		"\nseen by: the space dev (@dev: alice and carol; its folder is spaces/dev/). Not for a page or task outside the space"
	const devTitle = "dev: alice and carol see this page"
	want := map[string][2]string{
		"spaces/~/alice/x": {alices, ""}, "spaces/~/alice/index": {alices, ""}, "Spaces/~/Alice/x": {alices, ""},
		"spaces/~/bob/../alice/x": {alices, ""},
		"spaces/~/bob/x":          {"\nseen by: only bob (a private page, in spaces/~/bob/)", ""},
		"spaces/dev/x":            {devs, devTitle}, "spaces/dev/index": {devs, devTitle}, "Spaces/Dev/x": {devs, devTitle},
		"spaces/ops/../dev/x": {devs, devTitle},
		"spaces/ops/x": {"\nseen by: the space ops (@ops: bob; its folder is spaces/ops/). Not for a page or task outside the space",
			"ops: bob sees this page"},
		"spaces/nobody/x": {"\nseen by: the space nobody (no entry: nobody; its folder is spaces/nobody/). Not for a page or task outside the space",
			"nobody: nobody sees this page"},
		// The group alice's folder, never the user alice's.
		"spaces/alice/x": {"\nseen by: the space alice (no entry: nobody; its folder is spaces/alice/). Not for a page or task outside the space",
			"alice: nobody sees this page"},
	}
	for _, slug := range slugs {
		if got := [2]string{wk.PageSeenBy(slug), wk.PageMark(slug, wiki.AsUser("alice")).Title}; got != want[slug] {
			t.Errorf("with users, %s: %q, want %q", slug, got, want[slug])
		}
	}
}

// PageMark of a space an entry reads: who reads and who writes, as its
// list writes them, the owners among who writes; a list without a reader
// still said by its people.
func TestTheMarkSaysWhoReadsAndWhoWrites(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:ops", "carol:dev")
	set := func(entries ...wiki.SpaceEntry) {
		t.Helper()
		if err := wk.SetSpaceMembers("", "dev", entries); err != nil {
			t.Fatal(err)
		}
	}
	set(wiki.SpaceEntry{Who: "everyone", Role: people.SpaceReads}, wiki.SpaceEntry{Who: "@dev", Role: people.SpaceOwns})
	if got, want := wk.PageMark("spaces/dev/x", wiki.AsUser("alice")).Title, "dev: everyone reads, @dev writes"; got != want {
		t.Errorf("a handbook: %q, want %q", got, want)
	}
	set(wiki.SpaceEntry{Who: "bob", Role: people.SpaceReads}, wiki.SpaceEntry{Who: "carol", Role: people.SpaceReads},
		wiki.SpaceEntry{Who: "alice", Role: people.SpaceOwns}, wiki.SpaceEntry{Who: "@ops", Role: people.SpaceWrites})
	if got, want := wk.PageMark("spaces/dev/x", wiki.AsUser("alice")).Title, "dev: bob and carol read, alice and @ops write"; got != want {
		t.Errorf("readers and writers: %q, want %q", got, want)
	}
	set(wiki.SpaceEntry{Who: "alice", Role: people.SpaceOwns}, wiki.SpaceEntry{Who: "bob", Role: people.SpaceWrites})
	if got, want := wk.PageMark("spaces/dev/x", wiki.AsUser("alice")).Title, "dev: alice and bob see this page"; got != want {
		t.Errorf("no reader: %q, want %q", got, want)
	}
}
