package content

import (
	"errors"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
)

// An undo that takes a page away ends the link to it, and undone in turn it
// brings the page back, not the link; a page it only rewrites keeps its own.
func TestAnUndoEndsTheShareLinksOfWhatItTakesAway(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	accesstest.Land(t, cn.Access, "alice", "Create old", map[string]*string{"main/old.md": plaintest.TextPtr("# Old\n")})
	accesstest.Land(t, cn.Access, "alice", "Create new, change old", map[string]*string{
		"main/new.md": plaintest.TextPtr("# New\n"), "main/old.md": plaintest.TextPtr("# Old\n\nChanged.\n")})
	tokens := map[string]string{}
	for _, slug := range []string{"main/new", "main/old"} {
		token, _, err := cn.MakeShare(alice, slug, false, 30)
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
		if _, err := cn.FindShare(tokens["main/new"], cn.Settings()); !errors.Is(err, access.ErrNoShare) {
			t.Errorf("the link to the page made answers %v (page back: %v), want none", err, back)
		}
		if l, err := cn.FindShare(tokens["main/old"], cn.Settings()); err != nil || l.Target != "main/old" {
			t.Errorf("the link to the page rewritten: %q, %v (page back: %v)", l.Target, err, back)
		}
	}
}
