package wiki

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/content"
	"zonewiki/internal/pagefiles"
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
	if err := restoreIt(t, wk, access.AsUser("alice"), "garden"); err != nil {
		t.Fatal(err)
	}
	wk.TakeSpacesNow()
	if path, ok := wk.UploadPath(garden, "a.png"); !ok || !pagefiles.Exists(path) {
		t.Errorf("a restored space's upload isn't served: %q %v", path, ok)
	}
}

// putTestFile writes text to rel in wk's data, for a test.
func putTestFile(t *testing.T, wk *Wiki, rel, text string) {
	t.Helper()
	path := filepath.Join(wk.Cfg.Data, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// copiesSaid: a plan's copies, each as the space it goes to names it and
// whether it was there already.
func copiesSaid(plan content.UploadPlan) []string {
	var out []string
	for _, c := range plan.Copies {
		out = append(out, fmt.Sprintf("%s:%v", c.Rel, c.There))
	}
	return out
}
