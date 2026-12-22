package spaces

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
)

// A user never loses sight of their own pages because a private space's
// file is there: the personal folder's view lists the space's folder among
// its subfolders, the space's own view its pages, its home is kept as a
// made space's is (no Delete, no Rename), and to anyone else none of it is
// there.
func TestAPrivateSpacesPagesStayInTheirUsersSight(t *testing.T) {
	wk := spacesSpacesWiki(t)
	spacesWriteSpace(t, wk, "~alice/journal", "title = Journal\n")
	spacesWritePages(t, wk, layouttest.Own("alice", "note"), layouttest.Private("alice", "journal", "index"), layouttest.Private("alice", "journal", "day"))
	alice, bob := &shared.Req{User: access.AsUser("alice")}, &shared.Req{User: access.AsUser("bob")}
	l, ok := wk.ListFolder(alice, layouttest.Own("alice"), pagefiles.FolderAsk{})
	if !ok || len(l.Folders) != 0 || len(l.Pages) != 1 { // the space's folder is no subfolder of home now (rule 6)
		t.Errorf("the personal folder: %+v", l)
	}
	if l, ok := wk.ListFolder(alice, layouttest.Private("alice", "journal"), pagefiles.FolderAsk{}); !ok || len(l.Pages) != 2 {
		t.Errorf("the space's folder: %+v", l)
	}
	if l, ok := wk.ListFolder(bob, layouttest.Private("alice", "journal"), pagefiles.FolderAsk{}); ok {
		t.Errorf("bob: %+v", l)
	}
	if !wk.IsProtected(layouttest.Private("alice", "journal", "index")) || wk.IsProtected(layouttest.Private("alice", "journal", "day")) {
		t.Errorf("its home: %+v, %v", wk.PlaceOf(layouttest.Private("alice", "journal", "index")), wk.IsPrivateHome(layouttest.Private("alice", "journal", "index")))
	}
}

// An upload of a private space is addressed by its user's name and its
// own (UploadURL), and every reader of a link to one knows it by that
// address: a page's links (uploadRefs, a space with a name or none), an
// assistant's read_file and the route (Access.UploadAt), a link written
// with spaces (SpacedUploadRE). A made space has no folder in its name.
func TestAPrivateSpacesUploadIsKnownByItsAddress(t *testing.T) {
	wk := spacesSpacesWiki(t)
	spacesWriteSpace(t, wk, "~alice/journal", "title = Journal\n")
	p, ok := wk.UploadPlace(access.AsUser("alice"), layouttest.Private("alice", "journal", "x"))
	if want := (place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}); !ok || p != want {
		t.Fatalf("UploadPlace %+v %v", p, ok)
	}
	url := pagefiles.UploadURL(p, "a b.png")
	if url != "/spaces/~alice/journal/_assets/a%20b.png" {
		t.Fatalf("UploadURL %q", url)
	}
	refs := pages.UploadRefs("![a]("+url+") ![b](/spaces/~alice/_assets/b.png) ![c](/dev/x/_assets/c.png)", "", nil)
	if len(refs) != 2 || refs[0].Folder != "spaces/~alice/journal" || refs[0].File != "a b.png" || refs[1].Folder != "spaces/~alice" {
		t.Errorf("uploadRefs %+v", refs)
	}
	for _, addr := range []string{"/spaces/~alice/journal/_assets/a.png", "/uploads/~alice/journal/a.png"} {
		if got, file, ok := wk.Access.UploadAt(addr); !ok || got != p || file != "a.png" {
			t.Errorf("UploadAt(%s): %+v %q %v", addr, got, file, ok)
		}
	}
	for _, addr := range []string{"/dev/x/_assets/a.png", "/uploads/dev/x/a.png"} {
		if _, ok := place.ParseUploadPath(addr); ok {
			t.Errorf("%s: a made space's subfolder is no upload's address", addr)
		}
	}
	if got := pagefiles.EncodeUploadLinks("![a](/spaces/~alice/journal/_assets/a b.png)", nil); got != "![a](/spaces/~alice/journal/_assets/a%20b.png)" {
		t.Errorf("EncodeUploadLinks %q", got)
	}
}

// A new page from a link on a page of alice's private space is offered in
// that space's folder, not the personal one; a private space she doesn't
// have is offered nowhere.
func TestANewPageFromAPrivateSpaceIsOfferedInIt(t *testing.T) {
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	alice := access.AsUser("alice")
	if _, err := wk.MakePrivateSpaceOp(ph, alice, "journal", ""); err != nil {
		t.Fatal(err)
	}
	from := access.NewFrom(wk.PlaceOf(layouttest.Private("alice", "journal", "day")))
	if target, _ := wk.SharedNewOffer(alice, "main/ideas", from); from != "private:journal" || target != layouttest.Private("alice", "journal", "ideas") {
		t.Errorf("%q: %q", from, target)
	}
	if target, _ := wk.SharedNewOffer(alice, "main/ideas", "private"); target != layouttest.Own("alice", "ideas") {
		t.Errorf("from the personal space: %q", target)
	}
	if target, _ := wk.SharedNewOffer(access.AsUser("bob"), "main/ideas", "private:journal"); target != "" {
		t.Errorf("bob, who has no journal: %q", target)
	}
}
