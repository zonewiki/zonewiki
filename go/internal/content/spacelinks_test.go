package content

// Content's own tests of a write pointing a space's bare links to missing
// pages into its space (PointIntoSpace): the editor's Done, an
// assistant's new page and its change of a page get it; an auto-save, a
// shared page and an import don't.

import (
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// spaceLinksFile: the text of the page slug in cn's wiki.
func spaceLinksFile(t *testing.T, cn *Content, slug string) string {
	t.Helper()
	return storeFile(t, cn, filepath.Join(cn.Cfg.Data, filepath.FromSlash(slug+".md")))
}

// A draft committed on its author's behalf (before another member's
// write, before Zonewiki exits idle) is committed as typed: the file stays
// what the author's editor holds, so the other's save and the author's
// next one go through, nothing refused as changed meanwhile; the author's
// Done keeps its links as typed (a bare link is in its page's space
// already on a wiki kept in a repository per space: pointIntoSpaceIn).
func TestPointIntoSpaceNotWhenADraftIsCommittedForItsAuthor(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	storetest.GitOn(t, cn.Store)
	alice, carol := access.AsUser("alice"), access.AsUser("carol")
	typed := "start\n[[idea]]\n"
	ph := sharedtest.HoldPages(t, cn)
	for _, slug := range []string{layouttest.Space("dev", "left"), layouttest.Space("dev", "taken"), layouttest.Space("dev", "saved")} {
		if err := cn.CreatePageOp(ph, alice, slug, "start\n", ""); err != nil {
			t.Fatal(err)
		}
		if err := cn.WriteDraft(ph, alice, draftSaveRead(cn, slug), typed, false); err != nil {
			t.Fatal(err)
		}
	}
	// carol's auto-save and Done, each committing alice's draft first.
	if err := cn.WriteDraft(ph, carol, draftSaveRead(cn, layouttest.Space("dev", "taken")), typed+"carol\n", false); err != nil {
		t.Errorf("carol's auto-save over alice's draft: %v", err)
	}
	if err := cn.WriteDraft(ph, carol, draftSaveRead(cn, layouttest.Space("dev", "saved")), typed+"carol\n", true); err != nil {
		t.Errorf("carol's Done over alice's draft: %v", err)
	}
	if got, want := spaceLinksFile(t, cn, layouttest.Space("dev", "saved")), typed+"carol\n"; got != want {
		t.Errorf("carol's Done: %q, want %q", got, want)
	}
	cn.CommitDrafts(ph)
	if got := spaceLinksFile(t, cn, layouttest.Space("dev", "left")); got != typed {
		t.Errorf("committed at the exit: %q, want it as typed", got)
	}
	if held, err := cn.IsUncommitted(cn.SafePath(layouttest.Space("dev", "left"))); held || err != nil {
		t.Errorf("left uncommitted (%v)", err)
	}
	// alice's editor goes on from the file it holds: her Done saves it.
	s := draftSaveRead(cn, layouttest.Space("dev", "left"))
	if err := cn.WriteDraft(ph, alice, s, typed, true); err != nil {
		t.Fatal(err)
	}
	if got, want := spaceLinksFile(t, cn, layouttest.Space("dev", "left")), typed; got != want {
		t.Errorf("alice's Done: %q, want %q", got, want)
	}
}
