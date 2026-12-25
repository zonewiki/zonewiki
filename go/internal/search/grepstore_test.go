package search_test

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/store/storetest"
)

// The wiki's grep reads through whichever store keeps the wiki (the
// SQLite store too, under the tag sqlitestore: its own grep), and only
// the pages the asker sees: bob's private page isn't alice's to grep.
func TestTheGrepReadsTheStoreForWhoSeesIt(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, map[string]string{
		"main/garden":                    "# Garden\n\nquillfeather beds\n",
		layouttest.Own("bob", "diary"):   "# Diary\n\nquillfeather secret\n",
		layouttest.Own("alice", "plans"): "# Plans\n\nno match here\n",
	})
	searchWithUsers(t, wk, "alice", "bob")
	hits, err := wk.GrepPages(t.Context(), access.AsUser("alice"), "quillfeather", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Slug != "main/garden" {
		t.Errorf("alice's grep: %+v, want garden's line alone", hits)
	}
	if wk.GrepsWithGo() != (!wk.Cfg.Caps.History || storetest.KeptWhole()) {
		t.Errorf("GrepsWithGo %v: Go's regexp unless git greps", wk.GrepsWithGo())
	}
	if hits, err := wk.GrepPages(t.Context(), access.AsUser("bob"), "quillfeather", false); err != nil || len(hits) != 2 {
		t.Errorf("bob's grep: %+v, %v: want garden's and his diary's", hits, err)
	}
}
