package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// mcpSQLiteUse: the test's wikis kept in the SQLite store until it ends,
// set in the build with the tag sqlitestore (mcpsqlite_sqlite_test.go);
// nil: the tests on it are skipped.
var mcpSQLiteUse func(t *testing.T)

// mcpOnSQLite: wikitest.New on the SQLite store, which can keep a history
// and nothing more of git's, with alice and bob as its users, and the
// tools on it; skipped in a build without the tag. Not parallel: the
// store a wiki is kept in is the process's (storetest.OpenerInUse()).
func mcpOnSQLite(t *testing.T, pages map[string]string) (*wiki.Wiki, *Tools) {
	t.Helper()
	if mcpSQLiteUse == nil {
		t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
	}
	mcpSQLiteUse(t)
	wk := wikitest.New(t, pages)
	c := &wk.Store.Cfg.Caps
	c.History, c.Transfer, c.Upkeep = true, false, false
	wikitest.WithUsers(t, wk, "alice", "bob")
	return wk, toolsFor(wk)
}

// mcpSQLiteSays: the tool's answer, failing t on its error or where it
// doesn't say want.
func mcpSQLiteSays(t *testing.T, tool string, out string, err error, want string) string {
	t.Helper()
	if err != nil || !strings.Contains(out, want) {
		t.Errorf("%s: want %q in %.400q (%v)", tool, want, out, err)
	}
	return out
}

// On a SQLite wiki read_page finds a page by its name (not "No page" for
// having no file) and gives its text, and says the page has no file
// rather than naming one that isn't there, on the host too.
func TestOnSQLiteReadPageGivesTheTextAndNoFile(t *testing.T) {
	wk, tl := mcpOnSQLite(t, map[string]string{"main/notes": "# Notes\n\nKept words.\n"})
	out, err := tl.readPage(storeReadsArgs("slug", "main/notes"), "", access.AsUser("alice"))
	mcpSQLiteSays(t, "read_page", out, err, "Kept words.")
	mcpSQLiteSays(t, "read_page", out, err, "file: "+mcpNoFile)
	wk.Store.Cfg.HostData = "/srv/wiki" // the container's: no file there either
	out, err = tl.searchWiki(storeReadsArgs("query", "kept words"), "", access.AsUser("alice"))
	mcpSQLiteSays(t, "search_wiki", out, err, "file: "+mcpNoFile)
}

// mcpWayOnce: the build's store whose next look at a page fails (a file
// on its way), and no later one.
type mcpWayOnce struct {
	storage.Store
	fails *bool
}

func (s mcpWayOnce) Stat(ctx context.Context, slug string) (storage.PageInfo, error) {
	if *s.fails {
		*s.fails = false
		return storage.PageInfo{}, syscall.ENOTDIR
	}
	return s.Store.Stat(ctx, slug)
}

// The store is asked once for a page's file: an ask that failed is no "this
// wiki keeps no files", though the next would be answered, nor a path: the
// file couldn't be told, on the host too.
func TestOnSQLiteAFileAskedForInVainIsUntold(t *testing.T) {
	wk, tl := mcpOnSQLite(t, map[string]string{"main/notes": "# Notes\n"})
	fails := false
	storetest.WrapOpened(t, wk.Store, func(s storage.Store) storage.Store { return mcpWayOnce{s, &fails} })
	for _, host := range []string{"", "/srv/wiki"} {
		wk.Store.Cfg.HostData = host
		fails = true
		if got, want := tl.hostFile("main/notes"), mcpFileUntold; got != want {
			t.Errorf("the ask failing: %q, want %q", got, want)
		}
		if got := tl.hostFile("main/notes"); got != mcpNoFile {
			t.Errorf("the store asked again: %q, want %q", got, mcpNoFile)
		}
	}
}

// On a SQLite wiki the tools that read every page's text read it from
// the store: check_links finds a page's broken link, list_tags its tag.
func TestOnSQLiteTheToolsReadEveryPagesText(t *testing.T) {
	_, tl := mcpOnSQLite(t, map[string]string{"main/notes": "---\ntags: [gardening]\n---\n# Notes\n\nSee [[nowhere-yet]].\n"})
	alice := access.AsUser("alice")
	out, err := tl.checkLinks(storeReadsArgs(), "", alice)
	mcpSQLiteSays(t, "check_links", out, err, "nowhere-yet")
	out, err = tl.listTags(storeReadsArgs(), "", alice)
	mcpSQLiteSays(t, "list_tags", out, err, "gardening")
}

// On a SQLite wiki history lists a page's versions, and the page, which
// has no file, isn't said to be deleted.
func TestOnSQLiteHistoryKeepsAPageThere(t *testing.T) {
	_, tl := mcpOnSQLite(t, map[string]string{"main/notes": "# Notes\n\nOne.\n"})
	alice := access.AsUser("alice")
	out, err := tl.history(storeReadsArgs("slug", "main/notes"), "", alice)
	mcpSQLiteSays(t, "history", out, err, "Versions of main/notes")
	if strings.Contains(out, "deleted") {
		t.Errorf("history of a page there says it is deleted: %.300q", out)
	}
}

// On a SQLite wiki, whose one store is the whole wiki, the tools print a
// version without a store: a page's history and the wiki-wide rows,
// restore_page likewise, which takes it so.
func TestOnSQLiteTheToolsPrintVersionsWithoutAStore(t *testing.T) {
	_, tl := mcpOnSQLite(t, nil)
	alice := access.AsUser("alice")
	for _, text := range []string{"# P\n", "# P\n\nmore\n"} {
		args := storeReadsArgs("slug", "main/p", "content", text)
		args["overwrite"] = json.RawMessage("true")
		if out, err := writeHeld(tl, (*Tools).writePage, args, "", alice); err != nil {
			t.Fatalf("write_page: %v (%.200q)", err, out)
		}
	}
	page, err := tl.history(storeReadsArgs("slug", "main/p"), "", alice)
	rows := regexp.MustCompile(`(?m)^(\S+) \| `).FindAllStringSubmatch(page, -1)
	if err != nil || len(rows) != 2 {
		t.Fatalf("history of main/p: %v, %d versions, want 2: %s", err, len(rows), page)
	}
	wide, err := tl.history(storeReadsArgs(), "", alice)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if !strings.Contains(wide, " | "+row[1]+" | ") {
			t.Errorf("the wiki's history doesn't name %s as the page's does: %s", row[1], wide)
		}
	}
	first := rows[1][1] // the newest is first
	restored, err := writeHeld(tl, (*Tools).restorePage, storeReadsArgs("slug", "main/p", "version", first), "", alice)
	mcpSQLiteSays(t, "restore_page", restored, err, "as of version "+first+" (")
	for name, out := range map[string]string{"history of main/p": page, "history": wide, "restore_page": restored} {
		if strings.Contains(out, "@") {
			t.Errorf("%s prints a version with a store: %s", name, out)
		}
	}
}

// On a SQLite wiki file_note reads the note's title, its heading on the
// page, from the store, never from a file the note doesn't have: it asks
// first, as the page is in another space than the note, and with the yes
// it is done.
func TestOnSQLiteFileNoteReadsTheNoteFromTheStore(t *testing.T) {
	note := layouttest.Own("alice", "2026-12-01_10-00-00_idea")
	_, tl := mcpOnSQLite(t, map[string]string{"main/plans": "# Plans\n", note: "# Seed list\n\nTomatoes.\n"})
	alice := access.AsUser("alice")
	_, err := writeHeld(tl, (*Tools).fileNote, storeReadsArgs("slug", note, "page", "main/plans"), "", alice)
	asked := regexp.MustCompile(`confirm="([^"]*)"`).FindStringSubmatch(fmt.Sprint(err))
	if asked == nil {
		t.Fatalf("file_note into another space asked nothing: %v", err)
	}
	out, err := writeHeld(tl, (*Tools).fileNote, storeReadsArgs("slug", note, "page", "main/plans", "confirm", asked[1]), "", alice)
	if err != nil {
		t.Fatalf("file_note with the yes: %v (%.200q)", err, out)
	}
	text, _, err := tl.wk.Access.PageStore().Read(context.Background(), "main/plans")
	if err != nil || !strings.Contains(text, "## Seed list (2026-12-01)\n\nTomatoes.") {
		t.Errorf("main/plans after it: %q, %v", text, err)
	}
}

// On a SQLite wiki the guides are found and read in the store: the
// wiki's guide and a folder's AGENTS.md are
// given by read_guides, asked by the write check, named in read_guides'
// description and the instructions; a guide no one but an admin changes
// is refused at once, as on git, not after its guides were read.
func TestOnSQLiteTheGuidesAreReadFromTheStore(t *testing.T) {
	_, tl := mcpOnSQLite(t, mcpGuidesPages)
	mcpGuidesGiven(t, tl)
}

// On a SQLite wiki a space's guide is given only to who sees the space
// (TestGuidesWalkAsksTheWikisGuideOfEverySpace holds it on git, and is
// left out here: its stores are split): alice of dev is given it, bob
// the wiki's alone.
func TestOnSQLiteASpacesGuideIsGivenToWhoSeesItAlone(t *testing.T) {
	wk, tl := mcpOnSQLite(t, map[string]string{"main/wiki-guide": "# Guide\n\nRule W.\n", "dev/AGENTS": "# Dev\n\nRule D.\n"})
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	for who, want := range map[string][]string{"alice": {"main/wiki-guide", "dev/AGENTS"}, "bob": {"main/wiki-guide"}} {
		found, err := tl.guidesFor("dev/new", access.AsUser(who))
		var got []string
		for _, g := range found {
			got = append(got, g.slug)
		}
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s's guides for a page of dev: %v %v, want %v", who, got, err, want)
		}
	}
}

// mcpGuidesPages: a wiki's guide and a folder's.
var mcpGuidesPages = map[string]string{
	"main/index":          "# Home\n",
	"main/wiki-guide":     "# Keeping\n\nFile under topics.\n",
	"main/garden/AGENTS":  "# Garden rules\n\nName the bed.\n",
	"main/garden/tomatos": "# Tomatos\n",
}

// mcpGuidesGiven: the guides of mcpGuidesPages are given, asked and named
// as TestOnSQLiteTheGuidesAreReadFromTheStore says, alice their reader.
func mcpGuidesGiven(t *testing.T, tl *Tools) {
	t.Helper()
	alice := access.AsUser("alice")
	out, err := tl.readGuides(storeReadsArgs("slug", "main/garden"), "", alice)
	for _, want := range []string{"File under topics.", "Name the bed.", "main/garden/AGENTS"} {
		mcpSQLiteSays(t, "read_guides", out, err, want)
	}
	err = tl.checkGuides(storeReadsArgs(), []string{"main/garden/beds"}, alice)
	if err == nil || !strings.Contains(err.Error(), "Name the bed.") || !strings.Contains(err.Error(), "File under topics.") {
		t.Errorf("a write without the guides: %v", err)
	}
	if got := tl.instructionsWithGuide(alice); !strings.Contains(got, "File under topics.") {
		t.Errorf("the instructions without the wiki's guide: %.300q", got)
	}
	var desc string
	for _, tool := range tl.toolList(alice) {
		if tool["name"] == "read_guides" {
			desc, _ = tool["description"].(string)
		}
	}
	if !strings.Contains(desc, `garden/: "Garden rules"`) {
		t.Errorf("read_guides' description doesn't name garden's guide: %.400q", desc)
	}
	err = tl.checkGuides(storeReadsArgs(), []string{"main/wiki-guide"}, alice)
	if err == nil || strings.Contains(err.Error(), "Nothing was written. These pages have guides") {
		t.Errorf("the wiki's guide, read-only to alice: %v, want refused before the guides", err)
	}
}

// On a SQLite wiki edit_page changes a page by its name (not "No page"
// for having no file).
func TestOnSQLiteEditPageChangesThePage(t *testing.T) {
	wk, tl := mcpOnSQLite(t, map[string]string{"main/notes": "# Notes\n\nOne.\n"})
	out, err := writeHeld(tl, (*Tools).editPageTool, storeReadsArgs("slug", "main/notes", "old_string", "One.", "new_string", "Two."), "", access.AsUser("alice"))
	if err != nil {
		t.Fatalf("edit_page: %v (%.300q)", err, out)
	}
	if text, _, err := wk.Access.PageStore().Read(context.Background(), "main/notes"); err != nil || text != "# Notes\n\nTwo.\n" {
		t.Errorf("notes after edit_page: %q (%v)", text, err)
	}
}

// On a SQLite wiki restore_page puts an older version of a page back, and
// delete_page says that it can.
func TestOnSQLiteRestorePagePutsAVersionBack(t *testing.T) {
	wk, tl := mcpOnSQLite(t, map[string]string{"main/notes": "# Notes\n\nOne.\n"})
	alice := access.AsUser("alice")
	if _, err := writeHeld(tl, (*Tools).editPageTool, storeReadsArgs("slug", "main/notes", "old_string", "One.", "new_string", "Two."), "", alice); err != nil {
		t.Fatal(err)
	}
	log, err := wk.Pages.GitLog(wk.Access.PagePathKey("main/notes"), 10)
	if err != nil || len(log) != 2 {
		t.Fatalf("%d versions (%v)", len(log), err)
	}
	out, err := writeHeld(tl, (*Tools).restorePage, storeReadsArgs("slug", "main/notes", "version", string(log[1].Sha.ID)), "", alice)
	if err != nil {
		t.Fatalf("restore_page: %v (%.300q)", err, out)
	}
	if text, _, err := wk.Access.PageStore().Read(context.Background(), "main/notes"); err != nil || text != "# Notes\n\nOne.\n" {
		t.Errorf("notes after restore_page: %q (%v)", text, err)
	}
	out, err = writeHeld(tl, (*Tools).deletePageTool, storeReadsArgs("slug", "main/notes"), "", alice)
	mcpSQLiteSays(t, "delete_page", out, err, unversionedPromise)
}
