package search_test

import (
	"fmt"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
)

// RelatedPages: at most five, all of them pages its asker finds however
// many closer ones they don't, of the listing it is given, and none linked
// either way.
func TestRelatedPagesAreFiveTheAskerFinds(t *testing.T) {
	t.Parallel()
	pages := map[string]string{"main/golf": "# Golf\n\nWerkstatt, Mechaniker, Bremsen. [[linked]]\n",
		"main/linked": "# Linked\n\nBremsen.\n", "main/links": "# Links\n\nBremsen, [[golf]].\n",
		"main/car": "# Car\n\nBremsen, rent.\n", "main/unlisted": "# Unlisted\n\nBremsen.\n", "main/secret/s": "# S\n\nBremsen, rent.\n"}
	for i := range 6 {
		pages[fmt.Sprintf("~/alice/home/b%d", i)] = "# Brakes\n\nBremsen.\n"
	}
	wk := testSearch(t, pages)
	searchWithUsers(t, wk, "alice", "bob")
	related := func(rq *shared.Req) []string {
		listed := map[string]bool{}
		for slug := range pages {
			listed[slug] = slug != "main/unlisted"
		}
		var out []string
		for _, r := range wk.RelatedPages(rq, "main/golf", listed, []pagefiles.PageRef{{Slug: "main/links"}}) {
			out = append(out, r.ID)
		}
		slices.Sort(out)
		return out
	}
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	if got := related(&shared.Req{User: bob}); got != nil {
		t.Errorf("without semantic search: %q", got)
	}
	x := searchSemanticIndex(t, wk)
	x.Sync()
	wk.Semantic = x
	if got := related(&shared.Req{User: bob}); !slices.Equal(got, []string{"main/car", "main/secret/s"}) {
		t.Errorf("bob: %q", got)
	}
	if got := related(&shared.Req{User: bob, Sharing: true}); !slices.Equal(got, []string{"main/car"}) {
		t.Errorf("bob, sharing: %q", got)
	}
	if got := related(&shared.Req{User: alice}); len(got) != 5 || slices.ContainsFunc(got, func(s string) bool { return s[0] != '~' }) {
		t.Errorf("alice: %q, want five of her own, the closest", got)
	}
}
