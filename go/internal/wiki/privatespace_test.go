package wiki

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/content"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
)

// Released Zonewiki (0.8.0) reads .zone/spaces/ flat and skips every entry
// whose name is no space's: ~alice is none, so its files are no made
// space's, in the book or in what the commands list.
func TestAPrivateSpacesFileIsNoMadeSpaces(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	names, err := wk.spaceFileNames()
	if err != nil || slices.ContainsFunc(names, func(n string) bool { return strings.Contains(n, "~") || n == "journal" }) {
		t.Errorf("%v %v", names, err)
	}
	if slices.Contains(wk.SpaceNames(), "journal") || wk.Settings().Spaces().Space("~alice") != nil {
		t.Error("a made space")
	}
}

// A user never loses sight of their own pages because a private space's
// file is there: the personal folder's view lists the space's folder among
// its subfolders, the space's own view its pages, its home is kept as a
// made space's is (no Delete, no Rename), and to anyone else none of it is
// there.
func TestAPrivateSpacesPagesStayInTheirUsersSight(t *testing.T) {
	wk := spacesWiki(t)
	writePages(t, wk, "spaces/~/alice/note", "spaces/~/alice/journal/index", "spaces/~/alice/journal/day")
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	alice, bob := &Req{User: AsUser("alice")}, &Req{User: AsUser("bob")}
	l, ok := wk.ListFolder(alice, "spaces/~/alice", FolderAsk{})
	if !ok || len(l.Folders) != 1 || l.Folders[0].Name != "journal" || l.Folders[0].Pages != 2 || len(l.Pages) != 1 {
		t.Errorf("the personal folder: %+v", l)
	}
	if l, ok := wk.ListFolder(alice, "spaces/~/alice/journal", FolderAsk{}); !ok || len(l.Pages) != 2 {
		t.Errorf("the space's folder: %+v", l)
	}
	if l, ok := wk.ListFolder(bob, "spaces/~/alice/journal", FolderAsk{}); ok {
		t.Errorf("bob: %+v", l)
	}
	if !wk.IsProtected("spaces/~/alice/journal/index") || wk.IsProtected("spaces/~/alice/journal/day") {
		t.Error("its home")
	}
}

// An upload of a private space is addressed by its user's name and its
// own (UploadURL), and every reader of a link to one knows it by that
// address: a page's links (uploadRefs, a space with a name or none), an
// assistant's read_file and the route (PrivateUploadRE), a link written
// with spaces (SpacedUploadRE). A made space has no folder in its name.
func TestAPrivateSpacesUploadIsKnownByItsAddress(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	p, ok := wk.UploadPlace(AsUser("alice"), "spaces/~/alice/journal/x")
	if want := (Place{Kind: place.OfUser, Name: "alice", Space: "journal"}); !ok || p != want {
		t.Fatalf("UploadPlace %+v %v", p, ok)
	}
	url := pagefiles.UploadURL(p, "a b.png")
	if url != "/spaces/~alice/journal/_assets/a%20b.png" {
		t.Fatalf("UploadURL %q", url)
	}
	refs := content.UploadRefs("![a]("+url+") ![b](/spaces/~alice/_assets/b.png) ![c](/spaces/dev/x/_assets/c.png)", "")
	if len(refs) != 2 || refs[0].Folder != "spaces/~alice/journal" || refs[0].File != "a b.png" || refs[1].Folder != "spaces/~alice" {
		t.Errorf("uploadRefs %+v", refs)
	}
	if m := place.PrivateUploadRE.FindStringSubmatch("/spaces/~alice/journal/_assets/a.png"); m == nil || m[2] != "~alice/journal" || m[3] != "a.png" {
		t.Errorf("PrivateUploadRE %q", m)
	}
	if place.PrivateUploadRE.MatchString("/spaces/dev/x/_assets/a.png") {
		t.Error("a made space's subfolder is no upload's address")
	}
	if got := pagefiles.EncodeUploadLinks("![a](/spaces/~alice/journal/_assets/a b.png)"); got != "![a](/spaces/~alice/journal/_assets/a%20b.png)" {
		t.Errorf("EncodeUploadLinks %q", got)
	}
}

// A page moved between a user's personal space and a private space of
// theirs asks nothing, as a move inside one space: nobody gains or loses
// it (docs/spec/spaces.md, Share… between spaces). Into another user's
// folder it still asks.
func TestAMoveBetweenOnesPrivateSpacesAsksNothing(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	writeSpace(t, wk, "~alice/papers", "title = Papers\n")
	for from, to := range map[string]string{"spaces/~/alice/x": "spaces/~/alice/journal/x", "spaces/~/alice/journal/x": "spaces/~/alice/papers/x"} {
		if ask := wk.MoveQuestion(map[string]string{from: to}); ask != nil {
			t.Errorf("%s → %s asks %q", from, to, ask.Said)
		}
	}
	if wk.MoveQuestion(map[string]string{"spaces/~/alice/journal/x": "spaces/~/bob/x"}) == nil {
		t.Error("into bob's folder asks nothing")
	}
}

// A page leaving alice's private space takes copies of her uploads alone:
// a link she wrote to bob's (his personal space's, his private space of
// the same name) names nothing of hers, and stays as it is
// (docs/spec/spaces.md, Moving pages between spaces).
func TestAPageLeavingAPrivateSpaceTakesNoOtherUsersUploads(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	writeSpace(t, wk, "~bob/journal", "title = His\n")
	writeSpace(t, wk, "dev", "members = alice:owns, bob:writes\n")
	for _, f := range []string{"spaces/~/bob/_assets/s.png", "spaces/~/bob/journal/_assets/s.png", "spaces/~/alice/journal/_assets/j.png", "spaces/~/alice/journal/p.md"} {
		path := filepath.Join(wk.Cfg.Data, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("# P\n![](/spaces/~bob/_assets/s.png) ![](/spaces/~bob/journal/_assets/s.png) ![](/spaces/~alice/journal/_assets/j.png)\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	plan, err := wk.PlanUploads(map[string]string{"spaces/~/alice/journal/p": "spaces/dev/p"})
	if err != nil || len(plan.Copies) != 1 || !strings.HasSuffix(plan.Copies[0].Src, filepath.FromSlash("alice/journal/_assets/j.png")) {
		t.Errorf("copies %+v, %v", plan.Copies, err)
	}
}
