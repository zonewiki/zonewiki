package search_test

import (
	"fmt"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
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

// A page with a [[task:…]] has the task's title in its vector: a visitor,
// who sees no task, has it as related to nothing and nothing to it, also
// where only the text its vector was made from had one, or only the text
// of now has.
func TestRelatedPagesTellAVisitorNothingOfTasks(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, map[string]string{"main/golf": "# Golf\n\nBremsen.\n", "main/car": "# Car\n\nBremsen, rent.\n",
		"main/task": "# Task\n\nBremsen. [[task:deadbeef]]\n", "main/had": "# Had\n\nBremsen. [[task:deadbeef]]\n", "main/has": "# Has\n\nBremsen.\n"})
	wk.Cfg.Public = store.PublicView
	x := searchSemanticIndex(t, wk)
	x.Sync()
	wk.Semantic = x
	for rel, text := range map[string]string{"main/had.md": "# Had\n\nBremsen, now without one.\n", "main/has.md": "# Has\n\nBremsen, now with [[task:deadbeef]]\n"} {
		searchByHand(t, wk, rel, &text)
	}
	listed := map[string]bool{"main/golf": true, "main/car": true, "main/task": true, "main/had": true, "main/has": true}
	for who, wants := range map[string]map[string]int{
		store.Visitor: {"main/golf": 1, "main/task": 0, "main/had": 0, "main/has": 0},
		"alice":       {"main/golf": 4, "main/task": 4, "main/had": 4, "main/has": 4},
	} {
		for slug, want := range wants {
			got := wk.RelatedPages(&shared.Req{User: access.AsUser(who)}, slug, listed, nil)
			if len(got) != want || want == 1 && got[0].ID != "main/car" {
				t.Errorf("%s, %s: %v, want %d (a visitor main/car alone)", who, slug, got, want)
			}
		}
	}
}
