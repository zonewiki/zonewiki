package content

import (
	"errors"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
)

// An undo that takes a page away ends the link to it, and to a folder it was
// the last page of; undone in turn it brings the page back, not the links; a page it only rewrites keeps its own.
// One brought back into a folder still shared asks nothing: it was there.
func TestAnUndoEndsTheShareLinksOfWhatItTakesAway(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	cn.Cfg.ShareLinks = true
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	accesstest.Land(t, cn.Access, "alice", "Create old", map[string]*string{"main/old.md": plaintest.TextPtr("# Old\n"), "main/g/stays.md": plaintest.TextPtr("# Stays\n")})
	accesstest.Land(t, cn.Access, "alice", "Create new, change old", map[string]*string{
		"main/new.md": plaintest.TextPtr("# New\n"), "main/f/only.md": plaintest.TextPtr("# Only\n"), "main/g/new.md": plaintest.TextPtr("# New\n"), "main/old.md": plaintest.TextPtr("# Old\n\nChanged.\n")})
	tokens := map[string]string{}
	for _, slug := range []string{"main/new", "main/old", "main/f", "main/g"} {
		token, _, err := cn.MakeShare(alice, slug, slug == "main/f" || slug == "main/g", 30)
		if err != nil {
			t.Fatal(err)
		}
		tokens[slug] = token
	}
	for _, back := range []bool{false, true} {
		if _, err := cn.UndoChangesOp(ph, alice, versionAtMain(t, cn, accesstest.Head(t, cn.Access)), "", nil); err != nil {
			t.Fatal(err)
		}
		if there := accesstest.PageIfThere(t, cn.Access, "main/new") != ""; there != back {
			t.Fatalf("the page new is there: %v, want %v", there, back)
		}
		if said, err := cn.ShareSaidTo(alice, "main/g/new"); err != nil || said == nil || (accesstest.PageIfThere(t, cn.Access, "main/g/new") != "") != back {
			t.Errorf("the shared folder's page is shown by %v, %v (want it back: %v)", said, err, back)
		}
		for _, gone := range []string{"main/new", "main/f"} {
			if _, err := cn.FindShare(tokens[gone], cn.Settings()); !errors.Is(err, access.ErrNoShare) {
				t.Errorf("the link to %s answers %v (page back: %v), want none", gone, err, back)
			}
		}
		if l, err := cn.FindShare(tokens["main/old"], cn.Settings()); err != nil || l.Target != "main/old" {
			t.Errorf("the link to the page rewritten: %q, %v (page back: %v)", l.Target, err, back)
		}
	}
}
