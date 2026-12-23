package mcp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// pageListSaid: what list_pages answers alice.
func pageListSaid(t *testing.T, tl *Tools) string {
	t.Helper()
	got, err := tl.listPages(storeReadsArgs(), "", access.AsUser("alice"))
	if err != nil {
		t.Fatalf("list_pages: %v", err)
	}
	return got
}

// list_pages asks no store again for each page: 200 pages in two spaces cost
// as many asks as 5. The slack is for what goes by the clock (the guides,
// read again after a second).
func TestListPagesAsksNoStorePerPageOnSQLiteToo(t *testing.T) {
	asks := func(n int) int64 {
		pages := map[string]string{}
		for i := range n {
			pages[fmt.Sprintf("%s/p%d", []string{"main", "dev"}[i%2], i)] = fmt.Sprintf("# P%d\n\n[[/main/p0]]\n", i)
		}
		wk := wikitest.New(t, pages)
		wikitest.WithGroups(t, wk, nil, "alice:dev")
		tl := toolsFor(wk)
		if got := pageListSaid(t, tl); !strings.Contains(got, fmt.Sprintf("all %d", n)) && !strings.Contains(got, fmt.Sprintf("100 of %d", n)) {
			t.Fatalf("list_pages lacks a page of %d: %.300s", n, got)
		}
		wk.Settle()
		before := wk.Store.StoreAsks.Load()
		pageListSaid(t, tl)
		return wk.Store.StoreAsks.Load() - before
	}
	if few, many := asks(5), asks(200); few == 0 || many-few >= 50 {
		t.Errorf("the stores were asked %d times for 5 pages, %d for 200; want about as often, and counted", few, many)
	}
}

// Who may find a page is asked after the listing: a user taken out of a
// space while list_pages answers is told none of its pages.
func TestListPagesLeavesOutASpaceLeftSinceItsListingOnSQLiteToo(t *testing.T) {
	wk, next := wikitest.AfterList(t, map[string]string{"main/a": "# Alpha\n", "dev/b": "# Beta\n"})
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:dev")
	tl := toolsFor(wk)
	if got := pageListSaid(t, tl); !strings.Contains(got, "dev/b | Beta") {
		t.Fatalf("before: %q", got)
	}
	did := next(func() { wikitest.WithGroups(t, wk, nil, "alice", "bob:dev") })
	if got := pageListSaid(t, tl); !did() || strings.Contains(got, "dev/b") || !strings.Contains(got, "main/a | Alpha") {
		t.Errorf("alice taken out of dev (%v) once the pages were listed: %q; want main/a, not dev/b", did(), got)
	}
}

// A space whose repository goes while list_pages answers, after its pages
// were listed, keeps them in this one answer by their titles, and the
// answer says that a part couldn't be read.
func TestListPagesKeepsTitlesOfASpaceGoneSinceItsListing(t *testing.T) {
	wikitest.OnDiskOnly(t, "a repository per space")
	wk, next := wikitest.AfterList(t, map[string]string{"main/a": "# Alpha\n", "dev/b": "# Beta\n"})
	wikitest.WithGroups(t, wk, nil, "alice:dev")
	storetest.GitOn(t, wk.Store, "dev")
	tl := toolsFor(wk)
	pageListSaid(t, tl)
	did := next(func() {
		git := filepath.Join(wk.Store.Cfg.Data, "dev", ".git")
		if err := os.Rename(git, git+"-away"); err != nil {
			t.Error(err)
		}
		if _, err := wk.Access.PageStore().Stat(t.Context(), "dev/b"); err == nil {
			t.Error("dev answers without its repository")
		}
	})
	if got := pageListSaid(t, tl); !did() || !strings.Contains(got, "dev/b | Beta") || !strings.HasSuffix(got, partUnread) {
		t.Errorf("dev's repository gone (%v) once the pages were listed: %q; want dev/b by its title, and a part unread", did(), got)
	}
}
