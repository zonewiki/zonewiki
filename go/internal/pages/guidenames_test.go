package pages

// Where the guides are, as the store lists them (guidenames.go), on git
// as on SQLite.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// The guides of a folder are its AGENTS.md and CLAUDE.md in any case, at
// the top wiki-guide first; the folders holding one come the top first,
// as a walk meets them; a line "@x.md" pulls in the page x of the guide's
// folder, and one that leaves the wiki pulls nothing.
func TestGuidesAreFoundInTheStoreOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Pages) {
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
	cn := testPages(t, map[string]string{"main/garden/notes": "# Notes\n"})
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

// A listing's Skipped naming only pages no guide can be counts as no
// guide missed, wrapped too (the router names its store before it); a
// skipped guide still counts.
func TestGuidesSkippedReadsAWrappedSkip(t *testing.T) {
	t.Parallel()
	notes := &storage.Skipped{Entries: []string{"notes: why"}, Pages: []string{"notes"}}
	guide := &storage.Skipped{Entries: []string{"AGENTS: why"}, Pages: []string{"AGENTS"}}
	if guidesSkipped(place.OneStore, "", fmt.Errorf("dev: %w", notes)) {
		t.Error("a wrapped skip of a page no guide can be: a guide missed")
	}
	if !guidesSkipped(place.OneStore, "", fmt.Errorf("dev: %w", guide)) {
		t.Error("a wrapped skip of a guide: none missed")
	}
}
