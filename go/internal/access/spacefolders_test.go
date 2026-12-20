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
// the rel's place, in a wiki with dev and alice's journal, as kept on one
// store and split into a store per space.
func TestSpaceFoldersTable(t *testing.T) {
	var table struct {
		Rows []struct {
			Rel, One, Spaces string
		}
	}
	if err := json.Unmarshal(spaceFoldersJSON, &table); err != nil || len(table.Rows) == 0 {
		t.Fatalf("the table: %v", err)
	}
	one := spacesWiki(t)
	writeSpace(t, one, "~alice/journal", "title = Journal\n")
	split := placeSpacedAccess(t)
	for _, r := range table.Rows {
		for _, c := range []struct {
			ac   *Access
			l    place.StoreLayout
			want string
		}{{one, place.OneStore, r.One}, {split, place.SpaceStores, r.Spaces}} {
			if c.ac.Layout() != c.l {
				t.Fatalf("the wiki is on %v, want %v", c.ac.Layout(), c.l)
			}
			if got := c.l.LinkedFolder(c.ac.PlaceOf(r.Rel)); got != c.want {
				t.Errorf("%v %q: %q, want %q", c.l, r.Rel, got, c.want)
			}
		}
	}
}
