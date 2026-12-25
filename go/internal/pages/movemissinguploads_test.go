package pages

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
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
		{layouttest.Private("alice", "journal", "x2"), layouttest.Private("alice", "journal"), "![a](_assets/a.png) [g](/uploads/dev/gone.png) <img src=\"/uploads/dev/gone.png\">\n"},
	} {
		cn := movesWiki(t)
		ph := sharedtest.HoldPages(t, cn)
		accesstest.WriteSpace(t, cn.Access, "~alice/journal", "title = Journal\n")
		movesPutFile(t, cn, layouttest.Uploads(layouttest.Space("dev"), "a.png"), []byte("a"))
		from := layouttest.Space("dev", "y")
		movesPutFile(t, cn, from+".md", []byte("![a](_assets/a.png) [g](_assets/gone.png) <img src=\"_assets/gone.png\">\n"))
		movesHistoryOn(t, cn)
		alice := access.AsUser("alice")
		if _, _, err := cn.RenamePageOp(ph, alice, from, c.to, "", yesTo(cn, alice, from, c.to)); err != nil {
			t.Errorf("to %s: %v", c.to, err)
			continue
		}
		if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, c.to+".md")); got != c.want {
			t.Errorf("moved to %s: %q, want %q", c.to, got, c.want)
		}
		if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Uploads(c.space, "a.png"))); got != "a" {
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
	for _, r := range uploadRefs("[a](_assets/x.pdf#p=1) [b](/_assets/c d.pdf)", "", uploadsThere{exists: nil}) {
		files = append(files, r.Folder+"|"+r.File)
	}
	if !slices.Equal(files, []string{"|c d.pdf"}) {
		t.Errorf("the scanner's refs: %q", files)
	}
}

// A page moved to another space with links whose names have a "]", a
// parenthesis that doesn't close or a title after them, their files in
// dev: each file is taken along and its link written whole for the copy
// from the page's new folder;
// the scanner reads such a name whole where its file is there (review 6a4
// round 2, findings 1 and 3).
func TestAMovedPagesLinksToNamesWithBracketsTakeTheirFiles(t *testing.T) {
	t.Parallel()
	exists := func(t string) bool { return t == "/_assets/Scan [2] copy.pdf" }
	var files []string
	for _, r := range uploadRefs("[a](/_assets/Scan [2] copy.pdf)", "", uploadsThere{exists: exists}) {
		files = append(files, r.Folder+"|"+r.File)
	}
	if !slices.Equal(files, []string{"|Scan [2] copy.pdf"}) {
		t.Errorf("the scanner's refs: %q", files)
	}
	cn := movesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	names := []string{"Scan [2] copy.pdf", "smile :) b.png", "p q.pdf", "a (1 b.pdf", "r ].pdf", "x y.pdf"}
	for _, n := range names {
		movesPutFile(t, cn, layouttest.Uploads(layouttest.Space("dev"), n), []byte(n))
	}
	from, to := layouttest.Space("dev", "y"), layouttest.Space("ops", "sub/x2")
	movesPutFile(t, cn, from+".md", []byte("[a](/spaces/dev/_assets/Scan [2] copy.pdf) [e](/spaces/dev/_assets/smile :) b.png)\n"+
		"[t](/spaces/dev/_assets/p q.pdf (v1)) [b](_assets/a (1 b.pdf) [r](_assets/r ].pdf) [c](_assets/x y.pdf (title))\n"))
	movesHistoryOn(t, cn)
	alice := access.AsUser("alice")
	if _, _, err := cn.RenamePageOp(ph, alice, from, to, "", yesTo(cn, alice, from, to)); err != nil {
		t.Fatal(err)
	}
	want := "[a](/spaces/ops/_assets/Scan%20%5B2%5D%20copy.pdf) [e](/spaces/ops/_assets/smile%20%3A%29%20b.png)\n" +
		"[t](/spaces/ops/_assets/p%20q.pdf (v1)) [b](../_assets/a%20%281%20b.pdf) [r](../_assets/r%20%5D.pdf) [c](../_assets/x%20y.pdf (title))\n"
	if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, to+".md")); got != want {
		t.Errorf("moved: %q, want %q", got, want)
	}
	for _, n := range names {
		if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Space("ops"), n))); got != n {
			t.Errorf("the copy of %q holds %q", n, got)
		}
	}
}

// A page moved between spaces of the same people with a relative link to
// a name with a "]" takes the file along, and the link is written whole,
// never cut at the name's first space, so a later move to other people's
// space still reads it and takes the file along (review 6a4 round 3).
func TestASamePeopleMoveTakesABracketedNameWhole(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "~alice/journal", "title = Journal\n")
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Own("alice"), "Scan [2] j.png"), []byte("j"))
	from, to := layouttest.Own("alice", "x"), layouttest.Private("alice", "journal", "sub/x")
	text := "![j](_assets/Scan [2] j.png)\n"
	movesPutFile(t, cn, from+".md", []byte(text))
	copied := layouttest.Uploads(layouttest.Private("alice", "journal"), "Scan [2] j.png")
	plan, err := cn.PlanUploads(map[string]string{from: to})
	if err != nil || !slices.Equal(copiesSaid(plan), []string{copied + ":false"}) {
		t.Fatalf("copies %q, %v", copiesSaid(plan), err)
	}
	want := "![j](../_assets/Scan%20%5B2%5D%20j.png)\n"
	if got := takenTextOf(t, cn, plan, from, to, text); got != want {
		t.Errorf("%q, want %q", got, want)
	}
	movesPutFile(t, cn, copied, []byte("j"))
	movesPutFile(t, cn, to+".md", []byte(want))
	movesStoresRead(t, cn) // the journal's page put by hand
	plan, err = cn.PlanUploads(map[string]string{to: layouttest.Space("dev", "x")})
	if err != nil || !slices.Equal(copiesSaid(plan), []string{layouttest.Uploads(layouttest.Space("dev"), "Scan [2] j.png") + ":false"}) {
		t.Errorf("on to dev: copies %q, %v", copiesSaid(plan), err)
	}
}

// A link to a name with a "]" whose file the store can't look at (a
// folder at its name) refuses the move to another space's people: never
// read short as a name no file has, which would move the page and leave
// the file behind (review 6a4 round 3).
func TestAMoveRefusesABracketedNameItCantLookAt(t *testing.T) {
	storeOnDiskOnly(t, "a folder at the file's name, made on disk")
	t.Parallel()
	cn := movesWiki(t)
	dir := filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Space("dev"), "Scan [2] c.pdf"))
	if err := os.MkdirAll(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	from := layouttest.Space("dev", "y")
	movesPutFile(t, cn, from+".md", []byte("[a](/spaces/dev/_assets/Scan [2] c.pdf)\n"))
	if plan, err := cn.PlanUploads(map[string]string{from: layouttest.Space("ops", "y")}); err == nil {
		t.Errorf("planned, copies %q", copiesSaid(plan))
	}
}
