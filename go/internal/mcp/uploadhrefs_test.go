package mcp

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// uploadHrefsWiki: alice in dev with her private space journal, bob in
// no space.
func uploadHrefsWiki(t *testing.T) *Tools {
	t.Helper()
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Spaces.MakePrivateSpaceOp(ph, access.AsUser("alice"), "journal", ""); err != nil {
			t.Fatal(err)
		}
	})
	return toolsFor(wk)
}

// upload_file's markdown links the file from the page it is for, relative
// to the page's file where the file is kept with the page (a main page, a
// group's, a private space's); a task's or none's by its address.
func TestUploadFileLinksRelativeFromItsPage(t *testing.T) {
	t.Parallel()
	tl := uploadHrefsWiki(t)
	alice := access.AsUser("alice")
	for _, c := range []struct{ page, file, want string }{
		{"notes/plan", "a.txt", "[a.txt](../_assets/a.txt)"},
		{"plans", "My Deck.txt", "[My Deck.txt](_assets/My%20Deck.txt)"},
		{"spaces/dev/recipes/soup", "d.txt", "[d.txt](../_assets/d.txt)"},
		{"spaces/~/alice/notes/x", "o.txt", "[o.txt](../_assets/o.txt)"},
		{"spaces/~/alice/journal/day", "p.png", "![p.png](_assets/p.png)"},
		{"", "n.txt", "[n.txt](/_assets/n.txt)"},
	} {
		got, err := writeHeld(tl, (*Tools).uploadFileTool, storeReadsArgs("filename", c.file, "text", "x", "page", c.page), "", alice)
		if err != nil || !strings.HasSuffix(got, "\n"+c.want) {
			t.Errorf("upload_file %s for %q: %q, %v; want the markdown %s", c.file, c.page, got, err, c.want)
		}
	}
}

// read_file takes a link relative to its page with that page: only a file
// of the page's own place's uploads, and only for who sees that place
// through their connection; a link reaching past the page's space, or into
// a private space from its user's personal space, is no file.
func TestReadFileReadsALinkRelativeToItsPage(t *testing.T) {
	t.Parallel()
	tl := uploadHrefsWiki(t)
	alice := access.AsUser("alice")
	for page, file := range map[string]string{"plans": "m.txt", "spaces/dev/x": "d.txt", "spaces/~/alice/x": "o.txt", "spaces/~/alice/journal/x": "j.txt"} {
		if _, err := writeHeld(tl, (*Tools).uploadFileTool, storeReadsArgs("filename", file, "text", "text of "+file, "page", page), "", alice); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		who            asker.Asker
		page, url, got string
	}{
		{alice, "recipes/soup", "../_assets/m.txt", "text of m.txt"},
		{alice, "plans.md", "_assets/m.txt?v=1", "text of m.txt"},
		{alice, "spaces/dev/a/b/c", "../../_assets/d.txt", "text of d.txt"},
		{alice, "spaces/~/alice/notes/x", "../_assets/o.txt", "text of o.txt"},
		{alice, "spaces/~/alice/journal/x", "_assets/j.txt", "text of j.txt"},
		{alice, "spaces/dev/x", "/spaces/dev/_assets/d.txt", "text of d.txt"}, // an address, page or not
		{access.AsUser("bob"), "plans", "_assets/m.txt", "text of m.txt"},
		{access.AsUser("bob"), "wiki-guide", "_assets/m.txt", "text of m.txt"}, // the guide's are the main space's
		// No file: past the page's space, another's place, or not the connection's.
		{alice, "plans", "spaces/dev/_assets/d.txt", ""},
		{alice, "a/b", "../../spaces/dev/_assets/d.txt", ""},
		{alice, "spaces/dev/x", "../../_assets/m.txt", ""},
		{alice, "spaces/~/alice/x", "journal/_assets/j.txt", ""},
		{alice, "spaces/~/alice/notes/x", "../journal/_assets/j.txt", ""},
		{alice, "spaces/~/alice/journal/x", "../_assets/o.txt", ""},
		{alice, "spaces/dev/x", "_assets/%2E%2E/d.txt", ""},
		{access.AsUser("bob"), "spaces/dev/x", "_assets/d.txt", ""},
		{access.AsUser("bob"), "spaces/~/alice/x", "_assets/o.txt", ""},
		{asker.Asker{Name: "alice", OnlySpaces: true}, "spaces/dev/x", "_assets/d.txt", ""},
		{asker.Asker{Name: "alice", NoPrivate: true}, "spaces/~/alice/journal/x", "_assets/j.txt", ""},
		{alice, "", "_assets/m.txt", ""},
	} {
		got, err := tl.readFileTool(storeReadsArgs("url", c.url, "page", c.page), "", c.who)
		switch {
		case c.got == "" && (err == nil || !strings.Contains(err.Error(), "relative to the page")):
			t.Errorf("%s reads %q on %q: %+v, %v; want no such file", c.who.Name, c.url, c.page, got, err)
		case c.got != "" && (err != nil || len(got) != 1 || !strings.HasSuffix(got[0].Text, "\n\n"+c.got)):
			t.Errorf("%s reads %q on %q: %+v, %v; want %q", c.who.Name, c.url, c.page, got, err, c.got)
		}
	}
}
