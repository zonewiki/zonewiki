package mcp

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// linksUnreadWiki: alice in zeta, bob in dev, both in main; main/m links
// to a page of each space and to two that aren't there.
func linksUnreadWiki(t *testing.T) (*wiki.Wiki, *Tools) {
	t.Helper()
	wk := wikitest.New(t, map[string]string{
		"main/m": "# M\n\n[[/main/n]] [[/zeta/z]] [[/dev/b]] [[/main/gone]]\n",
		"main/n": "---\ntags: garden\n---\n# N\n\nWORD [[m]]\n"})
	wikitest.WithGroups(t, wk, nil, "alice:zeta", "bob:dev")
	for rel, text := range map[string]string{"dev/a.md": "# A\n", "dev/b.md": "# B\n\n[[/main/m]]\n", "zeta/z.md": "# Z\n\n[[/main/m]]\n"} {
		wikitest.LandTexts(t, wk, "", "Add "+rel, map[string]*string{rel: &text})
	}
	return wk, toolsFor(wk)
}

// linksUnreadAsks: what the tools that say which pages link where, or
// which links are dead, answer user, by name.
func linksUnreadAsks(tl *Tools, user asker.Asker) map[string]func() (string, error) {
	out := map[string]func() (string, error){
		"read_page": func() (string, error) { return tl.readPage(storeReadsArgs("slug", "main/m"), "", user) },
		"new links": func() (string, error) {
			return tl.linkWarning("main/n", "", "[[/main/m]] [[/zeta/z]] [[/dev/b]] [[/main/gone]]\n", user), nil
		},
		"list_pages under dev": func() (string, error) { return tl.listPages(storeReadsArgs("under", "dev"), "", user) },
	}
	for name, ask := range partUnreadAsks {
		out[name] = func() (string, error) { return ask.call(tl, ask.args, "", user) }
	}
	return out
}

// A page of dev that can't be listed, its first or a later one, changes no
// answer of alice's by a word: she isn't in dev.
func TestLinkToolsPastAnUnlistedSpaceNotSeen(t *testing.T) {
	for _, rel := range []string{"dev/a", "dev/b"} {
		t.Run(rel, func(t *testing.T) {
			wk, tl := linksUnreadWiki(t)
			asks, before := linksUnreadAsks(tl, access.AsUser("alice")), map[string]string{}
			for name, ask := range asks {
				got, err := ask()
				if err != nil || strings.HasSuffix(got, partUnread) {
					t.Fatalf("%s, all listed: %q, %v", name, got, err)
				}
				before[name] = got
			}
			wikitest.Unlisted(t, wk, "dev", rel)
			for name, ask := range asks {
				if got, err := ask(); err != nil || got != before[name] {
					t.Errorf("%s: %q, %v; want as before: %q", name, got, err, before[name])
				}
			}
		})
	}
}

// Bob, who is in dev, is told that a part couldn't be read, and no link
// into dev is called dead; one that leads nowhere in main still is.
func TestLinkToolsCallNoLinkIntoAnUnlistedSpaceDead(t *testing.T) {
	for _, rel := range []string{"dev/a", "dev/b"} {
		t.Run(rel, func(t *testing.T) {
			wk, tl := linksUnreadWiki(t)
			wikitest.Unlisted(t, wk, "dev", rel)
			asks := linksUnreadAsks(tl, access.AsUser("bob"))
			for _, name := range []string{"read_page", "new links", "check_links"} {
				got, err := asks[name]()
				_, dead, _ := strings.Cut(got, map[string]string{"read_page": "\nBroken links", "new links": "\nNote: these new links", "check_links": "main/m: "}[name])
				if err != nil || !strings.Contains(dead, "[[/main/gone]]") || strings.Contains(dead, "/dev/b") || strings.Contains(dead, "/main/n") || !strings.HasSuffix(got, partUnread) {
					t.Errorf("%s: %q, %v; want /main/gone dead alone, and that a part couldn't be read", name, got, err)
				}
			}
			for _, name := range []string{"list_pages", "list_pages under dev"} {
				got, err := asks[name]()
				if te := (*toolError)(nil); !errors.As(err, &te) || !strings.Contains(err.Error(), "couldn't all be listed") || strings.Contains(err.Error(), "dev") {
					t.Errorf("%s: %q, %v; want the tool's words, no place named", name, got, err)
				}
			}
			if got, err := tl.checkLinks(storeReadsArgs("under", "dev"), "", access.AsUser("bob")); err == nil {
				t.Errorf("check_links under dev: %q; want refused, not that none is broken", got)
			}
		})
	}
}

// What a write says of the links goes by the same pages: a replace's new
// links, and the pages that link to one deleted.
func TestWritesSayTheLinksPastAnUnlistedSpace(t *testing.T) {
	for who, unread := range map[string]bool{"alice": false, "bob": true} {
		t.Run(who, func(t *testing.T) {
			wk, tl := linksUnreadWiki(t)
			main := filepath.Join(store.StateDirIn(wk.Store.Cfg.Data), people.SpaceFilesDir, place.MainSpaceFile)
			if err := os.WriteFile(main, []byte("members = alice:owns, bob:owns\n"), 0o600); err != nil {
				t.Fatal(err) // owners write past a guide of dev's that can't be read
			}
			wikitest.WithGroups(t, wk, nil, "alice:zeta", "bob:dev") // the file taken up
			wikitest.Unlisted(t, wk, "dev", "dev/b")
			if got := linksUnreadSay(t, tl, who); strings.HasSuffix(got, partUnread) != unread {
				t.Errorf("delete_page: %q; want a part unread said %v", got, unread)
			}
		})
	}
}

// linksUnreadSay: who replaces WORD in main/n by links, and deletes it;
// what the deletion says.
func linksUnreadSay(t *testing.T, tl *Tools, who string) string {
	t.Helper()
	user := access.AsUser(who)
	args := storeReadsArgs("find", "WORD", "replace", "[[/main/m]] [[/dev/b]] [[/main/none]]", "under", "main")
	args["dry_run"] = []byte("false")
	got, err := replaceNow(tl, args, "", user)
	_, dead, _ := strings.Cut(got, "pages that don't exist (yet): ")
	if dead, _, _ = strings.Cut(dead, "\n"); err != nil || dead != "[[/main/none]]" || strings.HasSuffix(got, partUnread) != (who == "bob") {
		t.Errorf("replace_in_pages: %q, %v; want /main/none alone called new and dead", got, err)
	}
	got, err = writeHeld(tl, (*Tools).deletePageTool, storeReadsArgs("slug", "main/n"), "", user)
	if err != nil || !strings.Contains(got, "\nThese pages still link to it: main/m") {
		t.Errorf("delete_page: %q, %v; want main/m named", got, err)
	}
	return got
}

// A page that is listed but can't be read may link to the one asked for:
// read_page, list_pages and delete_page say so to who finds it, and to no one else;
// the log names the page once.
func TestLinkToolsSayAPageTheyCouldntReadOnSQLite(t *testing.T) {
	fail, wrap := storetest.Failing(t)
	storetest.WrapStores(t, sqliteInUse(), "a page whose read fails is a double's of the SQLite store", wrap)
	wk, tl := linksUnreadWiki(t)
	wk.Pages.PageMetaEntryOf("main/m")      // so that no read of them all fills the entries
	text := "# B, by hand\n\n[[/main/m]]\n" // of a stamp no entry is kept for
	wikitest.ByHand(t, wk, "dev/b.md", &text)
	*fail = "Read dev/b"
	logged := privateToldLog(t, func() {
		for who, told := range map[string]bool{"alice": false, "bob": true, "bob's connection without dev": false} {
			user := access.AsUser(who)
			if strings.HasSuffix(who, "without dev") {
				user = access.AsUser("bob").WithSpaces([]string{"main"})
			}
			read, err := tl.readPage(storeReadsArgs("slug", "main/m"), "", user)
			if err != nil || !strings.Contains(read, "main/n") || strings.HasSuffix(read, partUnread) != told {
				t.Errorf("read_page, %s: %q, %v; want a page unread said %v", who, read, err, told)
			}
			listed, err := tl.listPages(storeReadsArgs("under", "main"), "", user)
			if err != nil || !strings.Contains(listed, "main/m | M | ") || strings.HasSuffix(listed, partUnread) != told {
				t.Errorf("list_pages, %s: %q, %v; want a page unread said %v, as its links aren't counted", who, listed, err, told)
			}
			x := "# X\n"
			wikitest.LandTexts(t, wk, "", "Add x", map[string]*string{"main/x.md": &x})
			gone, err := writeHeld(tl, (*Tools).deletePageTool, storeReadsArgs("slug", "main/x"), "", user)
			if err != nil || strings.HasSuffix(gone, partUnread) != told {
				t.Errorf("delete_page, %s: %q, %v; want a page unread said %v", who, gone, err, told)
			}
		}
	})
	if n := strings.Count(logged, "dev/b: "); n != 1 {
		t.Errorf("dev/b in the log %d times, want once:\n%s", n, logged)
	}
}
