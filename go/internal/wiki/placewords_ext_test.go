package wiki_test

import (
	"testing"
	"zonewiki/internal/wiki/wikitest"
)

// PageSeenBy and GroupTitle, which say a page's place by its slug, for each
// kind of place and spelling, with users and without.
func TestWhoSeesAPageInWords(t *testing.T) {
	wk := wikitest.New(t, nil)
	slugs := []string{"notes/x", "index", "private/alice/x", "private/alice/index", "Private/Alice/x", "private/bob/../alice/x",
		"private/bob/x", "private/zed/x", "private/x", "private", "groups/dev/x", "groups/dev/index", "Groups/Dev/x",
		"groups/ops/../dev/x", "groups/ops/x", "groups/nobody/x", "groups/Not_A_Group/x", "groups/x", "groups",
		"_tasks/files/t1/_assets/a.png"}
	for _, slug := range slugs {
		if seen, title := wk.PageSeenBy(slug), wk.GroupTitle(slug); seen != "" || title != "" {
			t.Errorf("without users, %s: %q, %q", slug, seen, title)
		}
	}

	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:ops", "carol:dev")
	const alices, devs = "\nseen by: only alice (a private page, in private/alice/)",
		"\nseen by: the group @dev only (alice and carol; its folder is groups/dev/). Not for a page or task outside the group"
	const devTitle = "@dev: alice and carol see this page"
	want := map[string][2]string{
		"private/alice/x": {alices, ""}, "private/alice/index": {alices, ""}, "Private/Alice/x": {alices, ""},
		"private/bob/../alice/x": {alices, ""},
		"private/bob/x":          {"\nseen by: only bob (a private page, in private/bob/)", ""},
		"groups/dev/x":           {devs, devTitle}, "groups/dev/index": {devs, devTitle}, "Groups/Dev/x": {devs, devTitle},
		"groups/ops/../dev/x": {devs, devTitle},
		"groups/ops/x": {"\nseen by: the group @ops only (bob; its folder is groups/ops/). Not for a page or task outside the group",
			"@ops: bob sees this page"},
		"groups/nobody/x": {"\nseen by: the group @nobody only (nobody; its folder is groups/nobody/). Not for a page or task outside the group",
			"@nobody: nobody sees this page"},
	}
	for _, slug := range slugs {
		if got := [2]string{wk.PageSeenBy(slug), wk.GroupTitle(slug)}; got != want[slug] {
			t.Errorf("with users, %s: %q, want %q", slug, got, want[slug])
		}
	}
}
