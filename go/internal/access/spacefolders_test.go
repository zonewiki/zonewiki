package access

import (
	_ "embed"
	"encoding/json"
	"testing"
)

// spaceFoldersJSON: the folder of the space a page rel is in, as the
// editor's data-folder names it; the browser's
// mdtext.js spaceFolderOf is held to the same rows (tests/test_js_links.py).
//
//go:embed testdata/spacefolders.json
var spaceFoldersJSON []byte

// Every row of testdata/spacefolders.json is what LinkedFolder answers of
// the rel's place, in a wiki with dev and alice's journal (the column
// spaces; one, the old layout's, is read by nothing any more).
func TestSpaceFoldersTable(t *testing.T) {
	var table struct {
		Rows []struct {
			Rel, Spaces string
		}
	}
	if err := json.Unmarshal(spaceFoldersJSON, &table); err != nil || len(table.Rows) == 0 {
		t.Fatalf("the table: %v", err)
	}
	ac := placeSpacedAccess(t)
	for _, r := range table.Rows {
		if got := ac.Layout().LinkedFolder(ac.PlaceOf(r.Rel)); got != r.Spaces {
			t.Errorf("%q: %q, want %q", r.Rel, got, r.Spaces)
		}
	}
}
