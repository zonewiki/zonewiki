package pages

import (
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared/sharedtest"
)

// A group's page moved to another group or to a private space, with a
// relative link to a file that isn't there and one to a file that is: the
// file there is taken along and linked; the missing one's link becomes
// dev's address only where every reader of where the page goes sees dev
// (owned, alice alone; alice's private space journal, alice being in
// dev), and stays as written for readers dev doesn't cover (ops, bob in
// it), never naming dev to them (the cover rules, WithinIn, as people's
// tests have them).
func TestAGroupPagesLinkToNoFileIsWrittenByWhoReadsWhereItGoes(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ to, space, want string }{
		{layouttest.Space("ops", "x2"), layouttest.Space("ops"), "![a](_assets/a.png) [g](_assets/gone.png) <img src=\"_assets/gone.png\">\n"},
		{layouttest.Space("owned", "sub/x2"), layouttest.Space("owned"), "![a](../_assets/a.png) [g](/uploads/dev/gone.png) <img src=\"/uploads/dev/gone.png\">\n"},
		{layouttest.Own("alice", "journal/x2"), layouttest.Own("alice", "journal"), "![a](_assets/a.png) [g](/uploads/dev/gone.png) <img src=\"/uploads/dev/gone.png\">\n"},
	} {
		cn := movesWiki(t)
		ph := sharedtest.HoldPages(t, cn)
		writeSpace(t, cn, "~alice/journal", "title = Journal\n")
		movesPutFile(t, cn, layouttest.Uploads(layouttest.Space("dev"), "a.png"), []byte("a"))
		from := layouttest.Space("dev", "y")
		movesPutFile(t, cn, from+".md", []byte("![a](_assets/a.png) [g](_assets/gone.png) <img src=\"_assets/gone.png\">\n"))
		alice := access.AsUser("alice")
		if _, _, err := cn.RenamePageOp(ph, alice, from, c.to, "", yesTo(cn, alice, from, c.to)); err != nil {
			t.Errorf("to %s: %v", c.to, err)
			continue
		}
		if got := storeFile(t, cn, filepath.Join(cn.Cfg.Data, c.to+".md")); got != c.want {
			t.Errorf("moved to %s: %q, want %q", c.to, got, c.want)
		}
		if got := storeFile(t, cn, filepath.Join(cn.Cfg.Data, layouttest.Uploads(c.space, "a.png"))); got != "a" {
			t.Errorf("moved to %s: the copy of a.png holds %q", c.to, got)
		}
	}
}

// A relative link written with spaces in the file's name, which the
// render encodes (EncodeUploadLinks), is moved whole: written for the new
// folder, encoded; as it was at the same depth.
func TestAMovedPagesSpacedRelativeUploadLinkMovesWhole(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	text := "[s](_assets/My Deck.pdf) [t](./_assets/a b.png) x\n"
	want := "[s](../../_assets/My%20Deck.pdf) [t](../../_assets/a%20b.png) x\n"
	if got := movedHrefsText(t, cn, layouttest.Space("dev", "x"), layouttest.Space("dev", "deep/er/x"), text); got != want {
		t.Errorf("moved down: %q, want %q", got, want)
	}
	if got := movedHrefsText(t, cn, layouttest.Space("dev", "x"), layouttest.Space("dev", "y"), text); got != text {
		t.Errorf("a rename beside it: %q", got)
	}
}

// A link with a query, a fragment, no extension or a "(title)" ends at its
// own ")": moved, it and the spaced link after it on the line are each
// written for the new folder; the cross-place scanner reads an address
// with spaces after such a link whole (review 6a4, finding 1).
func TestAMovedPagesUploadLinksBesideASpacedOneMoveEachAlone(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	for in, want := range map[string]string{
		"[p](_assets/a.pdf?v=1) [b](_assets/c.pdf) [d](_assets/e f.pdf)\n": "[p](../_assets/a.pdf?v=1) [b](../_assets/c.pdf) [d](../_assets/e%20f.pdf)\n",
		"[a](_assets/notes) and [b](_assets/y z.pdf)\n":                    "[a](../_assets/notes) and [b](../_assets/y%20z.pdf)\n",
		"[x](_assets/a.png (v1.2))\n":                                      "[x](../_assets/a.png (v1.2))\n",
	} {
		if got := movedHrefsText(t, cn, layouttest.Space("dev", "x"), layouttest.Space("dev", "deep/x"), in); got != want {
			t.Errorf("moved down: %q, want %q", got, want)
		}
	}
	var files []string
	for _, r := range UploadRefs("[a](_assets/x.pdf#p=1) [b](/_assets/c d.pdf)", "") {
		files = append(files, r.Folder+"|"+r.File)
	}
	if !slices.Equal(files, []string{"|c d.pdf"}) {
		t.Errorf("the scanner's refs: %q", files)
	}
}
