package mcp

import (
	"fmt"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/search"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// create_task asks no store for each page to tell which tags are new, with a
// tag or without: 200 pages cost as many asks as 5. The slack is for what
// goes by the clock (the guides, read again after a second).
func TestCreateTaskAsksNoStorePerPageOnSQLiteToo(t *testing.T) {
	for _, c := range []struct{ name, fields, says string }{
		{"without a tag", `{"title": "Water the roses"}`, ""},
		{"with a tag", `{"title": "Water the roses", "tags": ["odd", "t3"]}`, "nowhere else yet: #odd."},
	} {
		t.Run(c.name, func(t *testing.T) {
			asks := func(n int) int64 {
				pages := map[string]string{}
				for i := range n {
					pages[fmt.Sprintf("main/p%d", i)] = fmt.Sprintf("---\ntags: [t%d]\n---\n# P%d\n", i, i)
				}
				wk := wikitest.New(t, pages)
				wikitest.WithUsers(t, wk, "alice")
				tl, alice := toolsFor(wk), access.AsUser("alice")
				// The first makes the index.
				if _, err := tl.createTaskTool(storeReadsArgs("title", "Prune"), "", alice); err != nil {
					t.Fatal(err)
				}
				wk.Settle()
				before := wk.Store.StoreAsks.Load()
				said, err := tl.createTaskTool(underLockObj(t, c.fields), "", alice)
				if err != nil || !strings.Contains(said, c.says) || strings.Contains(said, "nowhere else") != (c.says != "") {
					t.Fatalf("%d pages: %q, %v; want %q", n, said, err, c.says)
				}
				took := wk.Store.StoreAsks.Load() - before
				before = wk.Store.StoreAsks.Load()
				if tl.newTagsHint(&shared.Req{User: alice}, nil, nil) != "" || wk.Store.StoreAsks.Load() != before {
					t.Error("which of no tags are new: a store was asked, or something said")
				}
				return took
			}
			few, many := asks(5), asks(200)
			if few == 0 || many-few >= 50 {
				t.Errorf("the stores were asked %d times for 5 pages, %d for 200; want about as often, and counted", few, many)
			}
		})
	}
}

// Whose pages count is asked as the hint is made, not as the pages were
// listed and their index made: a user taken out of a space since is told
// what one who was never in it is.
func TestNewTagsLeaveOutASpaceLeftSinceTheListingOnSQLiteToo(t *testing.T) {
	wk, _ := searchUnreadWiki(t)
	tl, rq := toolsFor(wk), &shared.Req{User: access.AsUser("bob")}
	hint := func() string {
		return tl.newTagsHint(rq, map[string]bool{"deep": true, "odd": true, "plain": true}, func(*search.SearchDoc) bool { return false })
	}
	text := "---\ntags: [plain]\n---\n# P\n"
	wikitest.LandTexts(t, wk, "bob", "Add a page of all", map[string]*string{"main/p.md": &text})
	if got := hint(); !strings.Contains(got, "nowhere else yet: #odd.") {
		t.Fatalf("in dev: %q", got)
	}
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	if got := hint(); !strings.Contains(got, "nowhere else yet: #deep, #odd.") {
		t.Errorf("taken out of dev once the pages were listed: %q; want #deep new to them", got)
	}
}

// One page that can't be read, whose tags aren't known, keeps the hint from
// calling any tag new to who sees the page; who doesn't is told as before.
func TestNoTagIsNewBesideOnePageThatCantBeReadOnSQLite(t *testing.T) {
	fail, wrap := storetest.Failing(t)
	storetest.WrapStores(t, sqliteInUse(), "a page whose read fails is a double's of the SQLite store", wrap)
	wk, mine := searchUnreadWiki(t)
	tl, alice, bob := toolsFor(wk), access.AsUser("alice"), access.AsUser("bob")
	alices := tl.tagHints(mine, alice)
	if got := tl.tagHints(mine, bob); !strings.Contains(got, "nowhere else yet: #odd.") || !strings.Contains(alices, "#deep, #odd.") {
		t.Fatalf("bob %q, alice %q", got, alices)
	}
	text := "---\ntags: [odd]\n---\n# New\n"
	wikitest.ByHand(t, wk, "dev/new.md", &text)
	*fail = "Read dev/new"
	if got := tl.tagHints(mine, bob); strings.Contains(got, "nowhere else") {
		t.Errorf("bob: %q; want no tag called new", got)
	}
	if got := tl.tagHints(mine, alice); got != alices {
		t.Errorf("alice: %q; want as before: %q", got, alices)
	}
}

// One task file that can't be read as tasks keeps the hint from calling any
// tag new to who sees its space, though a search goes on without it; who
// doesn't is told as before.
func TestNoTagIsNewBesideOneBrokenTaskFileOnSQLiteToo(t *testing.T) {
	wk, mine := searchUnreadWiki(t)
	tl, alice, bob := toolsFor(wk), access.AsUser("alice"), access.AsUser("bob")
	alices := tl.tagHints(mine, alice)
	if got := tl.tagHints(mine, bob); !strings.Contains(got, "nowhere else yet: #odd.") || !strings.Contains(alices, "#deep, #odd.") {
		t.Fatalf("bob %q, alice %q", got, alices)
	}
	text := "{not tasks"
	wikitest.ByHand(t, wk, "dev/_tasks/lists/general/tasks.json", &text)
	if got := tl.tagHints(mine, bob); strings.Contains(got, "nowhere else") {
		t.Errorf("bob: %q; want no tag called new", got)
	}
	if got := tl.tagHints(mine, alice); got != alices {
		t.Errorf("alice: %q; want as before: %q", got, alices)
	}
}
