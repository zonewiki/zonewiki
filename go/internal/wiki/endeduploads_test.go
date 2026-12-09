package wiki

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
)

// endedUploadsPut: a.png put in garden's uploads, as a file an ended
// space keeps.
func endedUploadsPut(t *testing.T, wk *Wiki) {
	t.Helper()
	putTestFile(t, wk, "spaces/garden/_assets/a.png", "png")
}

// An ended space's uploads are served to no one: its owner and its member
// still read its pages, and UploadPath answers as for a name no file has
// (the web and MCP tests ask as an admin too), and a page of it that
// shows one would take no copy of it along (planUploads). Restore brings them back.
func TestAnEndedSpacesUploadsAreServedToNoOne(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	garden := Place{Kind: place.OfSpace, Name: "garden"}
	endedUploadsPut(t, wk)
	if _, ok := wk.UploadPath(garden, "a.png"); !ok {
		t.Fatal("a live space's upload is refused")
	}
	putTestFile(t, wk, "spaces/garden/x.md", "![a](/spaces/garden/_assets/a.png)\n")
	moved := map[string]string{"spaces/garden/x": "spaces/~/alice/x"}
	if plan, err := wk.PlanUploads(moved); err != nil || len(plan.Copies) != 1 {
		t.Fatalf("a page moving with a live space's file: %q %v", copiesSaid(plan), err)
	}
	if _, err := endIt(t, wk, access.AsUser("alice"), "garden", SpacePagesDelete, "", ""); err != nil {
		t.Fatal(err)
	}
	putTestFile(t, wk, "spaces/garden/x.md", "![a](/spaces/garden/_assets/a.png)\n")
	for _, u := range []string{"alice", "bob"} {
		if !wk.Sees(garden, access.AsUser(u)) {
			t.Errorf("%s, in the ended space, doesn't read it", u)
		}
	}
	if path, ok := wk.UploadPath(garden, "a.png"); ok {
		t.Errorf("an ended space's upload is served: %s", path)
	}
	if _, ok := wk.UploadPath(garden, "none.png"); ok {
		t.Error("a missing upload of an ended space is a file")
	}
	if plan, err := wk.PlanUploads(moved); err != nil || len(plan.Copies) != 0 {
		t.Errorf("its page, moved, takes its file along: %q %v", copiesSaid(plan), err)
	}
	if err := wk.RestoreSpaceOp(access.AsUser("alice"), "garden", restoreSpaceYes(wk, access.AsUser("alice"), "garden")); err != nil {
		t.Fatal(err)
	}
	wk.TakeSpacesNow()
	if path, ok := wk.UploadPath(garden, "a.png"); !ok || !pagefiles.Exists(path) {
		t.Errorf("a restored space's upload isn't served: %q %v", path, ok)
	}
}

// A space whose file can't be read may be ended: its uploads are served
// to no one until it can be read.
func TestAnUnreadableSpacesUploadsAreServedToNoOne(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	endedUploadsPut(t, wk)
	file := wk.StatePath(people.SpaceFilesDir, "garden")
	if err := os.Chmod(file, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(file, 0o600) })
	if _, err := os.ReadFile(file); err == nil {
		t.Skip("the file is read anyway (root with DAC_OVERRIDE)")
	}
	wk.TakeSpacesNow()
	garden := Place{Kind: place.OfSpace, Name: "garden"}
	if path, ok := wk.UploadPath(garden, "a.png"); ok {
		t.Errorf("an upload of a space whose file can't be read is served: %s", path)
	}
	if err := os.Chmod(file, 0o600); err != nil {
		t.Fatal(err)
	}
	wk.TakeSpacesNow()
	if path, ok := wk.UploadPath(garden, "a.png"); !ok || !pagefiles.Exists(filepath.Clean(path)) {
		t.Errorf("once readable, its upload isn't served: %q %v", path, ok)
	}
}
