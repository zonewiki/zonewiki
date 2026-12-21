package access

import (
	_ "embed"
	"encoding/json"
	"testing"
	"zonewiki/internal/place"
)

// spaceFoldersJSON: the folder of the space a page rel is in, as the
// editor's data-folder names it, under each layout; the browser's
// mdtext.js spaceFolderOf is held to the same rows (tests/test_js_links.py).
//
//go:embed testdata/spacefolders.json
var spaceFoldersJSON []byte

// Every row of testdata/spacefolders.json is what LinkedFolder answers of
// the rel's place, in a wiki with dev and alice's journal: in the old
// layout as zonewiki format reads it (OneStorePlaceOf), and on a store per
// space.
func TestSpaceFoldersTable(t *testing.T) {
	var table struct {
		Rows []struct {
			Rel, One, Spaces string
		}
	}
	if err := json.Unmarshal(spaceFoldersJSON, &table); err != nil || len(table.Rows) == 0 {
		t.Fatalf("the table: %v", err)
	}
	ac := placeSpacedAccess(t)
	for _, r := range table.Rows {
		if got := place.OneStore.LinkedFolder(OneStorePlaceOf(ac.Settings(), r.Rel)); got != r.One {
			t.Errorf("OneStore %q: %q, want %q", r.Rel, got, r.One)
		}
		if got := ac.Layout().LinkedFolder(ac.PlaceOf(r.Rel)); got != r.Spaces {
			t.Errorf("SpaceStores %q: %q, want %q", r.Rel, got, r.Spaces)
		}
	}
}
