package mcp

// What the tools say, and leave undone, where a part of what the asker
// sees can't be listed: never "no such page", nor a replace in part.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// unlistedShut makes the folder rel of wk unreadable until the test's end.
func unlistedShut(t *testing.T, wk *wiki.Wiki, rel string) {
	t.Helper()
	shut := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
}

// unlistedAsks: what alice's tools answer that go by a listing, by name.
func unlistedAsks(tl *Tools) map[string]func() (string, error) {
	alice := access.AsUser("alice")
	return map[string]func() (string, error){
		"replace_in_pages": func() (string, error) {
			args := storeReadsArgs("find", "BUG", "replace", "ISSUE")
			args["dry_run"] = []byte("false")
			return writeHeld(tl, (*Tools).replaceInPages, args, "", alice)
		},
		"replace_in_pages under": func() (string, error) {
			return writeHeld(tl, (*Tools).replaceInPages, storeReadsArgs("find", "BUG", "replace", "ISSUE", "under", "main/shut"), "", alice)
		},
		"search_wiki under": func() (string, error) {
			return tl.searchWiki(storeReadsArgs("query", "bug", "under", "main/shut"), "", alice)
		},
		"rename_page": func() (string, error) {
			return writeHeld(tl, (*Tools).renamePageTool, storeReadsArgs("slug", "main/shut", "new_slug", "main/open"), "", alice)
		},
		"read_guides": func() (string, error) { return tl.readGuides(storeReadsArgs("slug", "main/shut"), "", alice) },
	}
}

// unlistedRefused fails the test where a tool of unlistedAsks answers
// anything but that the pages couldn't all be listed.
func unlistedRefused(t *testing.T, tl *Tools) {
	t.Helper()
	for name, ask := range unlistedAsks(tl) {
		got, err := ask()
		if te := (*toolError)(nil); !errors.As(err, &te) || !strings.Contains(err.Error(), "couldn't all be listed") || strings.Contains(err.Error(), "shut") {
			t.Errorf("%s: %q, %v; want refused, the pages not all listed, no place named", name, got, err)
		}
	}
}

func TestToolsRefuseWhereAFolderCantBeListed(t *testing.T) {
	wikitest.OnDiskOnly(t, "a folder that can't be read")
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n\nBUG-1\n", "main/shut/b": "# B\n\nBUG-2\n", "main/z": "# Z\n\nBUG-3\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	unlistedShut(t, wk, "main/shut")
	tl := toolsFor(wk)
	unlistedRefused(t, tl)
	for slug, want := range map[string]string{"main/a": "# A\n\nBUG-1\n", "main/z": "# Z\n\nBUG-3\n"} {
		if got, _, err := wk.Access.PageStore().Read(context.Background(), slug); err != nil || got != want {
			t.Errorf("%s holds %q, %v; want %q", slug, got, err, want)
		}
	}
	alice := access.AsUser("alice")
	if err := tl.underSeen("main/a", alice); err != nil {
		t.Errorf("a page that was listed: %v", err)
	}
	if got, err := tl.readGuides(storeReadsArgs("slug", "main/a"), "", alice); err != nil {
		t.Errorf("read_guides of a page that is there: %q, %v", got, err)
	}
}

// A folder that can't be read in a place alice doesn't see refuses her
// nothing and is told to her by nothing.
func TestToolsPassOverAnUnlistedFolderNotSeen(t *testing.T) {
	wikitest.OnDiskOnly(t, "a folder that can't be read")
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n\nBUG-1\n", "~/bob/home/shut/b": "# B\n\nBUG-2\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	unlistedShut(t, wk, "~/bob/home/shut")
	tl := toolsFor(wk)
	if got, err := unlistedAsks(tl)["replace_in_pages"](); err != nil || !strings.HasPrefix(got, "Replaced 1 occurrence on 1 page") {
		t.Errorf("replace_in_pages: %q, %v", got, err)
	}
	for _, under := range []string{"~/bob/home/shut", "~/bob/home/none"} {
		if err := tl.underSeen(under, access.AsUser("alice")); err == nil || !strings.HasPrefix(err.Error(), "No pages under") {
			t.Errorf("%s: %v; want no pages", under, err)
		}
	}
}

func TestOnSQLiteToolsRefuseWhereThePagesCantBeListed(t *testing.T) {
	wk, tl := mcpOnSQLite(t, map[string]string{"main/a": "# A\n\nBUG-1\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	file := filepath.Join(t.TempDir(), "file") // the database below it can't be opened
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	wk.Store.Cfg.Data = filepath.Join(file, "data")
	unlistedRefused(t, tl)
}

// unlistedAdminOutsideMain: a wiki of pages whose admin alice is outside
// the main space, and her.
func unlistedAdminOutsideMain(t *testing.T, pages map[string]string) (*wiki.Wiki, access.Asker) {
	t.Helper()
	wk := wikitest.New(t, pages)
	main := filepath.Join(store.StateDirIn(wk.Store.Cfg.Data), people.SpaceFilesDir, place.MainSpaceFile)
	if err := os.MkdirAll(filepath.Dir(main), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(main, []byte("members = bob:owns\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wikitest.WithUsers(t, wk, "alice", "bob") // the stores read again, the file taken up
	wk.Store.Settings().Users["alice"].Role = people.RoleAdmin
	alice := access.AsUser("alice")
	if wk.Access.CanFind(alice, "main/a") || !wk.Access.CanWrite(alice, "main/wiki-guide") {
		t.Fatal("alice is no admin outside the main space")
	}
	return wk, alice
}

// An admin outside the main space still replaces in the wiki's guide, which
// they write though no list of theirs has it, and in no other page there.
func TestReplaceTakesTheWikisGuideOfAnAdminOutsideMain(t *testing.T) {
	wk, alice := unlistedAdminOutsideMain(t, map[string]string{"main/wiki-guide": "# Guide\n\nBUG-1\n", "main/a": "# A\n\nBUG-2\n"})
	got, err := writeHeld(toolsFor(wk), (*Tools).replaceInPages, storeReadsArgs("find", "BUG", "replace", "ISSUE"), "", alice)
	if err != nil || !strings.Contains(got, "main/wiki-guide") || strings.Contains(got, "main/a") {
		t.Errorf("replace_in_pages, dry: %q, %v", got, err)
	}
}

// The wiki's guide, read by an admin outside the main space, names none of
// its pages: neither those that link to it nor those close in meaning, of
// which her own are named.
func TestTheGuideReadOutsideMainNamesNoPageOfIt(t *testing.T) {
	const car = "Termin beim Mechaniker, Bremsen quietschen, Werkstatt.\n"
	wk, alice := unlistedAdminOutsideMain(t, map[string]string{"main/wiki-guide": "# Guide\n\n" + car,
		"main/a": "# A\n\n" + car, "main/b": "# B\n\n[[wiki-guide]]\n", "~/alice/home/c": "# C\n\n" + car, "~/alice/home/d": "# D\n\n[[/main/wiki-guide]]\n"})
	x := wikitest.SemanticIndex(t, wk)
	x.Sync()
	wk.Search.Semantic = x
	t.Cleanup(func() { wk.Search.Semantic = nil })
	got, err := toolsFor(wk).readPage(storeReadsArgs("slug", "main/wiki-guide"), "", alice)
	if err != nil || !strings.HasSuffix(got, "\nLinked from (1): ~/alice/home/d\nRelated, not linked (close in meaning): ~/alice/home/c") {
		t.Errorf("read_page: %q, %v", got, err)
	}
}

// Another user's folder that can't be read refuses that admin nothing, so
// it isn't told to her that there is one.
func TestReplaceOfAnAdminOutsideMainPastAnUnlistedFolderNotSeen(t *testing.T) {
	wikitest.OnDiskOnly(t, "a folder that can't be read")
	wk, alice := unlistedAdminOutsideMain(t, map[string]string{"main/wiki-guide": "# Guide\n\nBUG-1\n", "~/bob/home/shut/b": "# B\n\nBUG-2\n"})
	unlistedShut(t, wk, "~/bob/home/shut")
	got, err := writeHeld(toolsFor(wk), (*Tools).replaceInPages, storeReadsArgs("find", "BUG", "replace", "ISSUE"), "", alice)
	if err != nil || !strings.Contains(got, "main/wiki-guide") {
		t.Errorf("replace_in_pages, dry: %q, %v", got, err)
	}
}

// A place alice doesn't see whose store can't be listed at all, dev, comes
// before main in a listing of the whole wiki: her pages after it are still
// found, never said not to be there.
func TestToolsFindPagesPastAnUnlistedStoreNotSeen(t *testing.T) {
	wikitest.OnDiskOnly(t, "a folder that can't be read")
	wk := wikitest.New(t, map[string]string{"main/notes/a": "# A\n\nBUG-1\n", "~/alice/home/a": "# A\n\nBUG-2\n"})
	wikitest.WithGroups(t, wk, nil, "alice", "bob:dev")
	text := "# A\n"
	wikitest.LandTexts(t, wk, "bob", "Add dev/a", map[string]*string{"dev/a": &text}) // which makes dev's store
	unlistedShut(t, wk, "dev")
	if _, err := wk.Access.SeenPagesStrict(access.AsUser("bob"), ""); err == nil {
		t.Fatal("dev was listed")
	}
	tl, alice := toolsFor(wk), access.AsUser("alice")
	if err := tl.underSeen("main/notes", alice); err != nil {
		t.Errorf("search_wiki's under: %v; want its page found", err)
	}
	if folder, err := tl.folderArg("main/notes", alice); folder != "main/notes" || err != nil {
		t.Errorf("rename_page's folder: %q, %v; want main/notes", folder, err)
	}
	if slug, err := tl.guidedSlug("main/notes", alice); slug != "main/notes/page" || err != nil {
		t.Errorf("read_guides' folder: %q, %v; want main/notes/page", slug, err)
	}
}

// A folder that can't be read refuses no replace under another space she
// sees, still one anywhere in its own.
func TestUnlistedFolderRefusesItsOwnSpaceAlone(t *testing.T) {
	wikitest.OnDiskOnly(t, "a folder that can't be read")
	wk := wikitest.New(t, map[string]string{"main/open/a": "# A\n\nBUG-1\n", "main/shut/b": "# B\n\nBUG-2\n", "~/alice/home/c": "# C\n\nBUG-3\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	unlistedShut(t, wk, "main/shut")
	tl, alice := toolsFor(wk), access.AsUser("alice")
	for under, whole := range map[string]bool{"~/alice/home": true, "main/open": false, "main/shut": false, "Main": false, "": false} {
		got, err := writeHeld(tl, (*Tools).replaceInPages, storeReadsArgs("find", "BUG", "replace", "ISSUE", "under", under), "", alice)
		if (err == nil) != whole || whole && !strings.Contains(got, "ISSUE-3") || !whole && !strings.Contains(err.Error(), "couldn't all be listed") {
			t.Errorf("replace under %q: %q, %v; want done %v", under, got, err, whole)
		}
	}
}

// list_pages never says of a folder that it holds no page where one of its
// space couldn't be read.
func TestListPagesSaysNoneOfNoUnlistedFolder(t *testing.T) {
	wikitest.OnDiskOnly(t, "a folder that can't be read")
	wk := wikitest.New(t, map[string]string{"main/shut/b": "# B\n", "~/alice/home/c": "# C\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	unlistedShut(t, wk, "main/shut")
	tl, alice := toolsFor(wk), access.AsUser("alice")
	if got, err := tl.listPages(storeReadsArgs("under", "main/shut"), "", alice); err == nil || !strings.Contains(err.Error(), "couldn't all be listed") {
		t.Errorf("list_pages of the unread folder: %q, %v; want refused", got, err)
	}
	if got, err := tl.listPages(storeReadsArgs("under", "~/alice/home/none"), "", alice); err != nil || !strings.HasPrefix(got, "No pages under") {
		t.Errorf("list_pages of a folder that isn't, in another space: %q, %v", got, err)
	}
}

// unreadGuideReplaces: what a replace of alice's, no owner of main, does to
// her own page over all she may write and under her own space alone, once
// broken broke the wiki of main/a and dev/a and the guides are read anew;
// held: whether main/a is held from her by then.
func unreadGuideReplaces(t *testing.T, held bool, broken func(wk *wiki.Wiki), want map[string]string) {
	t.Helper()
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n\nBUG-1\n", "main/notes/AGENTS": "@style.md\n", "main/notes/style": "# Style\n", "~/alice/home/c": "# C\n\nBUG-2\n"})
	wikitest.WithGroups(t, wk, nil, "bob:dev", "alice")
	text := "# A\n"
	wikitest.LandTexts(t, wk, "bob", "Add dev/a", map[string]*string{"dev/a": &text}) // which makes dev's store
	broken(wk)
	alice := access.AsUser("alice")
	time.Sleep(time.Second) // the guides are read anew after a second
	if wk.Access.CanWrite(alice, "main/a") == held {
		t.Fatalf("alice writes main/a: %v", !held)
	}
	for _, under := range []string{"", "~/alice/home"} {
		args := storeReadsArgs("find", "BUG", "replace", "ISSUE", "under", under)
		args["dry_run"] = []byte("false")
		got, err := writeHeld(toolsFor(wk), (*Tools).replaceInPages, args, "", alice)
		own, _, rerr := wk.Access.PageStore().Read(context.Background(), "~/alice/home/c")
		if refused := want[under] == "BUG-2"; (err != nil) != refused || rerr != nil || !strings.Contains(own, want[under]) {
			t.Errorf("under %q: %q, %v; her page %q, %v; want %s in it", under, got, err, own, rerr, want[under])
		}
	}
}

// While a page a guide of main pulls in can't be read, alice, no owner of
// main, may change none of its pages: a replace over main's pages and her
// own refuses, never changes hers alone and says it is done. One under her
// own space still goes on.
func TestReplaceRefusesOverPagesAnUnreadGuideHolds(t *testing.T) {
	wikitest.OnDiskOnly(t, "a page that can't be read")
	unreadGuideReplaces(t, true, func(wk *wiki.Wiki) { unlistedShut(t, wk, "main/notes/style.md") },
		map[string]string{"": "BUG-2", "~/alice/home": "ISSUE-2"})
}

// A space alice doesn't see, dev, that can't be listed holds none of the
// pages she may write: her replace over them all goes on.
func TestReplaceGoesOnPastAnUnseenSpacesUnreadGuides(t *testing.T) {
	wikitest.OnDiskOnly(t, "a folder that can't be read")
	unreadGuideReplaces(t, false, func(wk *wiki.Wiki) { unlistedShut(t, wk, "dev") },
		map[string]string{"": "ISSUE-2", "~/alice/home": "ISSUE-2"})
}
