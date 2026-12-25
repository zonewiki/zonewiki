package pages

// A moved page's relative links to uploads (design 6a, Moves): each
// resolved with the page's old path and written for its new one, in
// every form the render resolves (markdown links, images, references,
// raw HTML's src, href, poster and srcset), so that each names the same
// file, or its copy, and never a file of the same name where the page is
// now; within a space, between spaces with a copy, between spaces of the
// same people; a folder's pages each from their own path.

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared/sharedtest"
)

// movedHrefsText: TakenText with no copies, under cn's layout, of a page
// of cn moving from oldSlug to newSlug.
func movedHrefsText(t *testing.T, cn *Pages, oldSlug, newSlug, text string) string {
	t.Helper()
	return takenTextOf(t, cn, UploadPlan{}, oldSlug, newSlug, text)
}

// Within a space, every form of relative link to an upload is written
// from the page's new folder: the same file; one that climbs above the
// space, or that the render doesn't resolve (an escape, a character
// reference: finding 12), stays as written, as does code.
func TestAMovedPagesUploadLinksNameTheSameFileFromItsNewFolder(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	text := "[d](_assets/d.pdf) ![i](./_assets/i.png \"t\") [q](_assets/q.png?v=1#f)\n" +
		"[s](<_assets/My Deck.pdf>) [w](\n  _assets/w.png)\n\n[r]: _assets/r.png\n\n" +
		"<img src=\"_assets/h.png\" srcset=\"_assets/s1.png 1x, _assets/s2.png 2x\"> <video poster=_assets/p.png></video> <a href='_assets/&#97;.png'>a</a>\n" +
		"[e](\\_assets/e.png) [n](&#95;assets/n.png) [up](../_assets/u.png) [far](sub/_assets/f.png) `_assets/c.png`\n"
	want := "[d](../../_assets/d.pdf) ![i](../../_assets/i.png \"t\") [q](../../_assets/q.png?v=1#f)\n" +
		"[s](<../../_assets/My%20Deck.pdf>) [w](\n  ../../_assets/w.png)\n\n[r]: ../../_assets/r.png\n\n" +
		"<img src=\"../../_assets/h.png\" srcset=\"../../_assets/s1.png 1x, ../../_assets/s2.png 2x\"> <video poster=../../_assets/p.png></video> <a href='../../_assets/a.png'>a</a>\n" +
		"[e](\\_assets/e.png) [n](&#95;assets/n.png) [up](../_assets/u.png) [far](sub/_assets/f.png) `_assets/c.png`\n"
	if got := movedHrefsText(t, cn, layouttest.Space("dev", "x"), layouttest.Space("dev", "deep/er/x"), text); got != want {
		t.Errorf("moved down:\n%s\nwant\n%s", got, want)
	}
	// Back up again: the same links as at first, but those it reads
	// written its own way (./, a reference, a space encoded).
	if got := movedHrefsText(t, cn, layouttest.Space("dev", "deep/er/x"), layouttest.Space("dev", "x"), want); !strings.HasPrefix(got, "[d](_assets/d.pdf) ![i](_assets/i.png \"t\")") {
		t.Errorf("moved back up:\n%s", got)
	}
	// At the same depth, nothing changes, however it is written.
	if got := movedHrefsText(t, cn, layouttest.Space("dev", "x"), layouttest.Space("dev", "y"), text); got != text {
		t.Errorf("a rename beside it:\n%s", got)
	}
}

// The render hands a markdown link's destination to its upload resolver
// as written, escapes and character references and all, which
// ResolveUpload refuses (TestResolveUploadRefuses): such a link resolves
// before no move and after none, so a move leaves it as written and it
// names no other file (finding 12, failing closed: broken before as after).
func TestAnEscapedUploadLinkResolvesNowhere(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	for _, href := range []string{`\_assets/e.png`, `&#95;assets/n.png`, `_assets\/e.png`} {
		text := "![x](" + href + ")\n"
		if got := movedHrefsText(t, cn, layouttest.Space("dev", "x"), layouttest.Space("ops", "x"), text); got != text {
			t.Errorf("%q moved as %q", text, got)
		}
	}
}

// An upload whose name ends as the render won't write in HTML (an end
// "-", "id") is still written for the new folder, its last byte encoded;
// a link to a page is left to rebaseLinks.
func TestAMovedHTMLUploadLinkTheRenderWontWriteIsEncoded(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	text := `<img src="_assets/id"> <img src="_assets/a-"> <a href="other">p</a>` + "\n"
	want := `<img src="../_assets/i%64"> <img src="../_assets/a%2D"> <a href="other">p</a>` + "\n"
	if got := movedHrefsText(t, cn, layouttest.Space("dev", "x"), layouttest.Space("dev", "d/x"), text); got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

// A move into another space resolves the relative links with the old
// path: a file taken along is linked relatively for the new path (a
// different file of the same name there gets the copy a number), one of a
// name no file has keeps its old space's absolute address, a link to a
// third space's file stays absolute.
func TestAPageMovedToAnotherSpaceLinksItsCopiesRelatively(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Main, "a.png"), []byte("a"))
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Main, "b.png"), []byte("b"))
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Space("dev"), "a.png"), []byte("not a"))
	movesPutFile(t, cn, "main/x.md", []byte("![a](_assets/a.png) <img src=\"_assets/b.png\"> [g](_assets/gone.png) [o](/spaces/ops/_assets/o.png)\n"))
	movesHistoryOn(t, cn)
	alice := access.AsUser("alice")
	to := layouttest.Space("dev", "sub/x")
	if _, _, err := cn.RenamePageOp(ph, alice, "main/x", to, "", yesTo(cn, alice, "main/x", to)); err != nil {
		t.Fatal(err)
	}
	want := "![a](../_assets/a-2.png) <img src=\"../_assets/b.png\"> [g](/uploads/main/gone.png) [o](/spaces/ops/_assets/o.png)\n"
	if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, to+".md")); got != want {
		t.Errorf("the moved page: %q, want %q", got, want)
	}
	for _, f := range []string{"a-2.png", "b.png"} {
		if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Space("dev"), f))); got == "" {
			t.Errorf("no copy %s", f)
		}
	}
}

// A move between spaces of the same people takes copies as any other does:
// its relative links name them, never the new space's file of the same
// name, and a later move to other people's space takes them along again.
func TestAMoveBetweenSpacesOfTheSamePeopleLinksTheCopies(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "~alice/journal", "title = Journal\n")
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Own("alice"), "j.png"), []byte("j"))
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Private("alice", "journal"), "j.png"), []byte("another j"))
	from, to := layouttest.Own("alice", "x"), layouttest.Private("alice", "journal", "x")
	text := "![j](_assets/j.png) <img srcset=\"_assets/j.png 2x\">\n"
	movesPutFile(t, cn, from+".md", []byte(text))
	plan, err := cn.PlanUploads(map[string]string{from: to})
	if err != nil || !slices.Equal(copiesSaid(plan), []string{layouttest.Uploads(layouttest.Private("alice", "journal"), "j-2.png") + ":false"}) {
		t.Fatalf("copies %q, %v", copiesSaid(plan), err)
	}
	want := "![j](_assets/j-2.png) <img srcset=\"_assets/j-2.png 2x\">\n"
	if got := takenTextOf(t, cn, plan, from, to, text); got != want {
		t.Errorf("%q, want %q", got, want)
	}
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Private("alice", "journal"), "j-2.png"), []byte("j"))
	movesPutFile(t, cn, to+".md", []byte(want))
	movesStoresRead(t, cn) // the journal's page put by hand
	plan, err = cn.PlanUploads(map[string]string{to: layouttest.Space("dev", "x")})
	if err != nil || !slices.Equal(copiesSaid(plan), []string{layouttest.Uploads(layouttest.Space("dev"), "j-2.png") + ":false"}) {
		t.Errorf("on to dev: copies %q, %v", copiesSaid(plan), err)
	}
	if got := takenTextOf(t, cn, plan, to, layouttest.Space("dev", "x"), want); got != want {
		t.Errorf("on to dev: %q, want %q", got, want)
	}
}

// A folder's move writes each page's links from its own new folder, and
// once: not rebased by rebaseLinks as well (finding 4); a link to a page
// is still rebased.
func TestAFolderMoveWritesEachPagesUploadLinksOnce(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	texts := map[string]string{"f/a.md": "![a](../_assets/a.png) [b](sub/b)\n", "f/sub/b.md": "![b](../../_assets/b.png)\n"}
	for rel, s := range texts {
		movesPutFile(t, cn, layouttest.Space("dev", rel), []byte(s))
	}
	alice := access.AsUser("alice")
	from, to := layouttest.Space("dev", "f"), layouttest.Space("dev", "g/f")
	if _, _, _, err := cn.MoveFolderOp(ph, alice, from, to, "", folderYes(cn, alice, from, to)); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"g/f/a.md": "![a](../../_assets/a.png) [b](sub/b)\n", "g/f/sub/b.md": "![b](../../../_assets/b.png)\n"}
	for rel, w := range want {
		if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Space("dev", rel))); got != w {
			t.Errorf("%s: %q, want %q", rel, got, w)
		}
	}
}

// A private page moved to a group with a link to a file that isn't there
// keeps that link as written (finding 1 of round 1): an address of the
// file where it would have stayed would name alice's private space to
// every reader of dev; the file it shows is taken along and linked.
func TestAPrivatePagesLinkToNoFileNamesNoPrivateSpaceWhereItGoes(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	accesstest.WriteSpace(t, cn.Access, "~alice/journal", "title = Journal\n")
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Private("alice", "journal"), "kept.png"), []byte("k"))
	from, to := layouttest.Private("alice", "journal", "plan"), layouttest.Space("dev", "sub/plan")
	movesPutFile(t, cn, from+".md", []byte("![p](_assets/plan.png) <img src=\"_assets/plan.png\"> ![k](_assets/kept.png)\n"))
	movesHistoryOn(t, cn)
	alice := access.AsUser("alice")
	if _, _, err := cn.RenamePageOp(ph, alice, from, to, "", yesTo(cn, alice, from, to)); err != nil {
		t.Fatal(err)
	}
	want := "![p](_assets/plan.png) <img src=\"_assets/plan.png\"> ![k](../_assets/kept.png)\n"
	if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, to+".md")); got != want {
		t.Errorf("the moved page: %q, want %q", got, want)
	}
}

// Two links to uploads that overlap in the text (a markdown link inside
// an attribute's query) refuse the move rather than write either half.
func TestTwoOverlappingUploadLinksRefuseTheMove(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	from, to := layouttest.Space("dev", "x"), layouttest.Space("dev", "d/x")
	_, err := TakenText(UploadPlan{}, from, to, cn.PlaceOf(from), cn.PlaceOf(to), true, "<a href=_assets/a.png?](_assets/b.png)>a</a>\n")
	if err == nil || !strings.Contains(err.Error(), "overlap") {
		t.Errorf("moved: %v", err)
	}
}

// An HTML link whose query the render won't write (an end "-") is written
// without it, naming the same file; a copy whose name no link can say
// refuses the move, never falling back to the file where it stays.
func TestAMovedUploadLinkThatCantBeWrittenAsItWasIsShortenedOrRefused(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	from, to := layouttest.Space("dev", "x"), layouttest.Space("dev", "d/x")
	if got := movedHrefsText(t, cn, from, to, `<img src="_assets/a.png?v-">`+"\n"); got != `<img src="../_assets/a.png">`+"\n" {
		t.Errorf("the query the render won't write: %q", got)
	}
	key, ok := uploadKey(cn.PlaceOf("main/x"), "a.png")
	if !ok {
		t.Fatal("no key")
	}
	if h, ok := movedUploadHref(map[string]string{key: ".hidden"}, to, cn.PlaceOf("main/x"), cn.PlaceOf(to), true, "a.png", "_assets/a.png"); ok {
		t.Errorf("a copy no link names written as %q", h)
	}
}
