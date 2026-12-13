package content

// Content's own tests of a write pointing a space's bare links to missing
// pages into its space (PointIntoSpace): the editor's Done, an
// assistant's new page and its change of a page get it; an auto-save, a
// shared page and an import don't.

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
)

// spaceLinksFile: the text of the page slug in cn's wiki.
func spaceLinksFile(t *testing.T, cn *Content, slug string) string {
	t.Helper()
	return fileText(t, filepath.Join(cn.Cfg.Data, filepath.FromSlash(slug+".md")))
}

// Every door's write of a page in a space points [[idea]] there; a link
// to a page there and one from the top stay.
func TestPointIntoSpaceOnEveryWrite(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	alice := access.AsUser("alice")
	links := "# N\n\n[[idea]] [[x]] [[/new]] [[spaces/dev/x]]\n"

	// The editor's Done, of the text its auto-save left: the auto-save
	// writes it as typed, Done points it.
	if err := cn.WriteDraft(alice, draftSaveRead(cn, "spaces/dev/notes"), links, false); err != nil {
		t.Fatal(err)
	}
	if got := spaceLinksFile(t, cn, "spaces/dev/notes"); got != links {
		t.Errorf("an auto-save changed the text: %q", got)
	}
	if err := cn.WriteDraft(alice, draftSaveRead(cn, "spaces/dev/notes"), links, true); err != nil {
		t.Fatal(err)
	}
	want := "# N\n\n[[spaces/dev/idea|idea]] [[x]] [[/new]] [[spaces/dev/x]]\n"
	if got := spaceLinksFile(t, cn, "spaces/dev/notes"); got != want {
		t.Errorf("Done: %q, want %q", got, want)
	}

	// An assistant's new page (write_page) and its change (edit_page).
	if err := cn.CreatePageOp(alice, "spaces/~/alice/plan", "[[todo|To do]]\n", ""); err != nil {
		t.Fatal(err)
	}
	if got := spaceLinksFile(t, cn, "spaces/~/alice/plan"); got != "[[spaces/~/alice/todo|To do]]\n" {
		t.Errorf("a new page: %q", got)
	}
	_, text, _, err := cn.ChangePageOp(alice, "spaces/dev/x", "Update", "", func(old string) (string, error) {
		return old + "\n[[idea#Top]]\n", nil
	})
	if err != nil || !strings.HasSuffix(text, "[[spaces/dev/idea#Top|idea › Top]]\n") || spaceLinksFile(t, cn, "spaces/dev/x") != text {
		t.Errorf("a change: %q, %v; the file %q", text, err, spaceLinksFile(t, cn, "spaces/dev/x"))
	}

	// A shared page's links stay as written.
	if _, text, _, err := cn.ChangePageOp(alice, "x", "Update", "", func(string) (string, error) { return links, nil }); err != nil || text != links {
		t.Errorf("a shared page: %q, %v", text, err)
	}
}

// Pointing one link into the space (the new page's editor's offer,
// LinkNewOp) changes that link alone: the page's other missing links stay
// as they are until the page is saved.
func TestPointIntoSpaceLeavesALinkNewOpsOtherLinks(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	p := moveLinkPage(t, cn, "spaces/dev/standup", "plan]] and [[orchard")
	if _, err := cn.LinkNewOp(access.AsUser("alice"), "spaces/dev/standup", "plan"); err != nil {
		t.Fatal(err)
	}
	if got, want := fileText(t, p), "# Notes\n\nSee [[spaces/dev/plan|plan]] and [[orchard]].\n"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
