package spaces

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// spacesSpacedWiki: testSpaces' wiki of pages (by their rels) on the
// stores main, dev, ~/alice/home and ~/alice/journal under SpaceStores,
// each store's folder made; the wiki's guide's reading forgotten, so it is
// read under that layout. Skipped where the wiki is kept in another store.
func spacesSpacedWiki(t *testing.T, pages map[string]string) *spacesTestWiki {
	t.Helper()
	if store.OpenerInUse() != nil {
		t.Skip("the wiki kept in another store is never split")
	}
	w := testSpaces(t, pages)
	keys := []storage.StoreKey{"main", "dev", "~/alice/home", "~/alice/journal"}
	for _, k := range keys {
		if err := os.MkdirAll(filepath.Join(w.Content.Cfg.Data, filepath.FromSlash(string(k))), 0o777); err != nil {
			t.Fatal(err)
		}
	}
	w.Content.SplitStores(place.SpaceStores, keys)
	w.Content.GuidePulls.Lock()
	w.Content.GuidePulls.Slugs = nil
	w.Content.GuidePulls.Unlock()
	return w
}

// Under SpaceStores the wiki's guide's own files are at the top of main
// (main/wiki-guide, main/AGENTS), not counted among the pages it pulls
// in where one pulls in another; a page it pulls in there is, as under
// OneStore (TestTheGuidesPulledPagesAreCountedOnEveryStore).
func TestSpacedGuidePulledPagesLeaveOutMainsTop(t *testing.T) {
	w := spacesSpacedWiki(t, map[string]string{"main/wiki-guide": "# Guide\n@notes.md\n@gone.md\n@AGENTS.md\n",
		"main/notes": "# Notes\n", "main/AGENTS": "# Top\n"})
	if n := w.guidePulledPages(); n != 1 {
		t.Errorf("pulled pages there: %d, want 1 (main/notes): %v", n, w.WikiGuidePulls())
	}
}
