package pages

// Where the guides are, as the store lists them (guidenames.go), on git
// as on SQLite.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// The guides of a folder are its AGENTS.md and CLAUDE.md in any case, at
// the top wiki-guide first; the folders holding one come the top first,
// as a walk meets them; a line "@x.md" pulls in the page x of the guide's
// folder, and one that leaves the wiki pulls nothing.
func TestGuidesAreFoundInTheStoreOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Pages) {
		for _, rel := range []string{"main/wiki-guide.md", "main/CLAUDE.md", "main/a/b/AGENTS.md", "main/a-c/claude.md", "main/a/b/notes.md", "main/a/guide.md"} {
			storeByHand(t, cn, rel, storeText("# Guide\n"))
		}
		if got, err := cn.GuidesIn("main"); err != nil || !slices.Equal(got, []string{"main/wiki-guide", "main/CLAUDE"}) {
			t.Errorf("the top's guides: %v, %v", got, err)
		}
		if got, err := cn.GuidesIn("main/a"); err != nil || len(got) != 0 {
			t.Errorf("a holds no guide: %v, %v", got, err)
		}
		if got, err := cn.GuidesIn("main/nowhere"); err != nil || len(got) != 0 {
			t.Errorf("a folder not there: %v, %v", got, err)
		}
		if got, _, err := cn.GuidedFolders(access.AsUser("alice")); err != nil || !slices.Equal(got, []string{"main", "main/a/b", "main/a-c"}) {
			t.Errorf("the guided folders: %v, %v", got, err)
		}
		file := cn.GuideFile("main/a/b/AGENTS")
		if file != filepath.Join(cn.WikiRoot(), "main", "a", "b", "AGENTS.md") {
			t.Errorf("the guide's file: %s", file)
		}
		if target, slug, ok := cn.GuidePull(file, "notes.md"); !ok || slug != "main/a/b/notes" || target != cn.GuideFile("main/a/b/notes") {
			t.Errorf("a pull of notes.md: %s %s %v", target, slug, ok)
		}
		if _, _, ok := cn.GuidePull(file, "../../../../out.md"); ok {
			t.Error("a pull out of the wiki pulls something")
		}
	})
}

// GuideText reads a page a guide pulls in through the store; one not
// there, and a folder where its file would be (no page's file), are no
// page, never an error.
func TestAGuidesPageIsReadAndAFolderInItsPlaceIsNone(t *testing.T) {
	cn := testPages(t, map[string]string{"main/garden/notes": "# Notes\n"})
	if err := os.MkdirAll(filepath.Join(cn.Cfg.Data, "main", "garden", "sub.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if text, there, err := cn.GuideText("main/garden/notes"); err != nil || !there || text != "# Notes\n" {
		t.Errorf("a page: %q, %v, %v", text, there, err)
	}
	for _, slug := range []string{"main/garden/sub", "main/garden/gone"} {
		if _, there, err := cn.GuideText(slug); err != nil || there {
			t.Errorf("%s: %v, %v, want no page", slug, there, err)
		}
	}
}

// A listing's Skipped naming only pages no guide can be counts as no
// guide missed, wrapped too (the router names its store before it); a
// skipped guide still counts.
func TestGuidesSkippedReadsAWrappedSkip(t *testing.T) {
	t.Parallel()
	notes := &storage.Skipped{Entries: []string{"notes: why"}, Pages: []string{"notes"}}
	guide := &storage.Skipped{Entries: []string{"AGENTS: why"}, Pages: []string{"AGENTS"}}
	if guidesSkipped(place.SpaceStores, "dev", fmt.Errorf("dev: %w", notes)) {
		t.Error("a wrapped skip of a page no guide can be: a guide missed")
	}
	if !guidesSkipped(place.SpaceStores, "dev", fmt.Errorf("dev: %w", guide)) {
		t.Error("a wrapped skip of a guide: none missed")
	}
}
