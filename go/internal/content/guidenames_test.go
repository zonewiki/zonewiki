package content

// Where the guides are, as the store lists them (guidenames.go), on git
// as on SQLite.

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The guides of a folder are its AGENTS.md and CLAUDE.md in any case, at
// the top wiki-guide first; the folders holding one come the top first,
// as a walk meets them; a line "@x.md" pulls in the page x of the guide's
// folder, and one that leaves the wiki pulls nothing.
func TestGuidesAreFoundInTheStoreOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Content) {
		for _, rel := range []string{"wiki-guide.md", "CLAUDE.md", "a/b/AGENTS.md", "a-c/claude.md", "a/b/notes.md", "a/guide.md"} {
			storeByHand(t, cn, rel, storeText("# Guide\n"))
		}
		if got, err := cn.GuidesIn(""); err != nil || !slices.Equal(got, []string{"wiki-guide", "CLAUDE"}) {
			t.Errorf("the top's guides: %v, %v", got, err)
		}
		if got, err := cn.GuidesIn("a"); err != nil || len(got) != 0 {
			t.Errorf("a holds no guide: %v, %v", got, err)
		}
		if got, err := cn.GuidesIn("nowhere"); err != nil || len(got) != 0 {
			t.Errorf("a folder not there: %v, %v", got, err)
		}
		if got, err := cn.GuidedFolders(); err != nil || !slices.Equal(got, []string{"", "a/b", "a-c"}) {
			t.Errorf("the guided folders: %v, %v", got, err)
		}
		file := cn.GuideFile("a/b/AGENTS")
		if file != filepath.Join(cn.WikiRoot(), "a", "b", "AGENTS.md") {
			t.Errorf("the guide's file: %s", file)
		}
		if target, slug, ok := cn.GuidePull(file, "notes.md"); !ok || slug != "a/b/notes" || target != cn.GuideFile("a/b/notes") {
			t.Errorf("a pull of notes.md: %s %s %v", target, slug, ok)
		}
		if _, _, ok := cn.GuidePull(file, "../../../out.md"); ok {
			t.Error("a pull out of the wiki pulls something")
		}
	})
}

// GuideText reads a page a guide pulls in through the store; one not
// there, and a folder where its file would be (no page's file), are no
// page, never an error.
func TestAGuidesPageIsReadAndAFolderInItsPlaceIsNone(t *testing.T) {
	cn := testContent(t, map[string]string{"garden/notes": "# Notes\n"})
	if err := os.MkdirAll(filepath.Join(cn.Cfg.Data, "garden", "sub.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if text, there, err := cn.GuideText("garden/notes"); err != nil || !there || text != "# Notes\n" {
		t.Errorf("a page: %q, %v, %v", text, there, err)
	}
	for _, slug := range []string{"garden/sub", "garden/gone"} {
		if _, there, err := cn.GuideText(slug); err != nil || there {
			t.Errorf("%s: %v, %v, want no page", slug, there, err)
		}
	}
}
