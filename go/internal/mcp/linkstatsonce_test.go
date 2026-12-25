package mcp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// linkStatsAsks: the tools that ask every page for its title or links, as
// alice calls them, by name: main/a read, main/new made (a title close to
// the other pages'), main/a deleted.
func linkStatsAsks(t *testing.T, wk *wiki.Wiki) map[string]func() string {
	tl, alice := toolsFor(wk), access.AsUser("alice")
	said := func(got string, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	return map[string]func() string{
		"read_page": func() string { return said(tl.readPage(storeReadsArgs("slug", "main/a"), "", alice)) },
		"write_page": func() string {
			return said(writeHeld(tl, (*Tools).writePage, storeReadsArgs("slug", "main/new", "content", "# Garden plan\n"), "", alice))
		},
		"delete_page": func() string {
			return said(writeHeld(tl, (*Tools).deletePageTool, storeReadsArgs("slug", "main/a"), "", alice))
		},
	}
}

// read_page, a new page's similar titles and delete_page ask no store again
// for each page: 200 pages in two spaces cost as many asks as 5. The slack
// is for what goes by the clock (the guides, read again after a second).
func TestLinkStatsAskNoStorePerPageOnSQLiteToo(t *testing.T) {
	for name, want := range map[string]string{"read_page": "dev/p1", "write_page": "- dev/p1 | Garden plans", "delete_page": "dev/p1"} {
		t.Run(name, func(t *testing.T) {
			asks := func(n int) int64 {
				pages := map[string]string{"main/a": "# Alpha\n"}
				for i := 1; i < n; i++ {
					pages[fmt.Sprintf("%s/p%d", []string{"main", "dev"}[i%2], i)] = "# Garden plans\n\n[[/main/a]]\n"
				}
				wk := wikitest.New(t, pages)
				wikitest.WithGroups(t, wk, nil, "alice:dev")
				pageListSaid(t, toolsFor(wk)) // the titles read once
				wk.Settle()
				before := wk.Store.StoreAsks.Load()
				if got := linkStatsAsks(t, wk)[name](); !strings.Contains(got, want) {
					t.Fatalf("%d pages: %.400q; want %s", n, got, want)
				}
				return wk.Store.StoreAsks.Load() - before
			}
			if few, many := asks(5), asks(200); few == 0 || many-few >= 50 {
				t.Errorf("the stores were asked %d times for 5 pages, %d for 200; want about as often, and counted", few, many)
			}
		})
	}
}

// Who may find a page is asked after the listing: alice, taken out of dev
// while the tool answers, is told none of its pages; nor is she of a space
// she was never in, ops.
func TestLinkStatsLeaveOutASpaceLeftSinceTheirListingOnSQLiteToo(t *testing.T) {
	const text = "# Garden plans\n\n[[/main/a]]\n"
	for _, name := range []string{"read_page", "write_page", "delete_page"} {
		t.Run(name, func(t *testing.T) {
			for _, leaves := range []bool{false, true} {
				wk, next := wikitest.AfterList(t, map[string]string{"main/a": "# Alpha\n", "main/b": text, "dev/b": text, "ops/b": text})
				wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:dev,ops")
				pageListSaid(t, toolsFor(wk))
				did := next(func() {
					if leaves {
						wikitest.WithGroups(t, wk, nil, "alice", "bob:dev,ops")
					}
				})
				got := linkStatsAsks(t, wk)[name]()
				if !did() || !strings.Contains(got, "main/b") || strings.Contains(got, "dev/b") == leaves || strings.Contains(got, "ops/b") {
					t.Errorf("alice taken out of dev %v once the pages were listed (%v): %q; want main/b, dev/b only where she stays, never ops/b", leaves, did(), got)
				}
			}
		})
	}
}

// A new page is told of the similar page its writer may find, though more
// than are named come before it in a space they aren't in.
func TestLinkStatsNameTheSimilarPageBehindHiddenOnesOnSQLiteToo(t *testing.T) {
	pages := map[string]string{"main/p": "# Garden plans\n"}
	for i := range 6 {
		pages[fmt.Sprintf("dev/p%d", i)] = "# Garden plans\n"
	}
	wk := wikitest.New(t, pages)
	wikitest.WithGroups(t, wk, nil, "alice", "bob:dev")
	if got := linkStatsAsks(t, wk)["write_page"](); !strings.Contains(got, "\n- main/p | Garden plans") || strings.Contains(got, "dev/") {
		t.Errorf("write_page: %q; want main/p named as similar, and nothing of dev", got)
	}
}

// linkStatsShut: the files of main/shut can't be looked at until the
// test's end, though their names can be read.
func linkStatsShut(t *testing.T, wk *wiki.Wiki) {
	t.Helper()
	shut := filepath.Join(wk.Store.Cfg.Data, "main", "shut")
	if err := os.Chmod(shut, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
}

// A page that can't be looked at is named in the log once, not at every
// call of the tools that ask every page for its title or links.
func TestLinkStatsLogAPageThatCantBeLookedAtOnce(t *testing.T) {
	wikitest.OnDiskOnly(t, "a folder with a mode")
	wk := wikitest.New(t, map[string]string{"main/a": "# Alpha\n", "main/shut/b": "# Beds\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	linkStatsShut(t, wk)
	asks := linkStatsAsks(t, wk)
	logged := privateToldLog(t, func() {
		for _, name := range []string{"read_page", "read_page", "write_page", "delete_page"} {
			asks[name]()
		}
	})
	n := 0 // its text's own failure, to open it, is another line
	for line := range strings.Lines(logged) {
		if strings.Contains(line, "lstat") && strings.Contains(line, "shut/b") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("main/shut/b in %d lines of the log, want 1:\n%s", n, logged)
	}
}

// A folder whose names can be read but not its files: a link to a page in
// it is not called broken, one to a page that isn't there is, and the answer
// says that a page couldn't be read, which may link here; the page is still
// named as similar by its name.
func TestLinkStatsCallNoPageBrokenThatCantBeLookedAt(t *testing.T) {
	wikitest.OnDiskOnly(t, "a folder with a mode")
	wk := wikitest.New(t, map[string]string{"main/a": "# Alpha\n\n[[shut/garden-plan]] [[gone]]\n", "main/shut/garden-plan": "# Beds\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	linkStatsShut(t, wk)
	asks := linkStatsAsks(t, wk)
	got := asks["read_page"]()
	if _, broken, _ := strings.Cut(got, "\nBroken links (no such page): "); broken != "[[gone]]"+partUnread {
		t.Errorf("read_page: %q; want [[gone]] alone broken, and that a part couldn't be read", got)
	}
	if got := toolsFor(wk).similarPages("main/new", "Garden plan", access.AsUser("alice")); len(got) != 1 || got[0].Slug != "main/shut/garden-plan" {
		t.Errorf("similar to Garden plan: %v; want main/shut/garden-plan", got)
	}
}
