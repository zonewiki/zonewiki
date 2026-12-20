package web

import (
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/spaces"
)

// A space's row names its folder as the layout keeps it: spaces/dev under
// OneStore, dev under SpaceStores, the name as spelled (spaceRows).
func TestSpaceRowsNameTheFolderUnderTheLayout(t *testing.T) {
	shown := []spaces.SpaceShown{{Space: people.Space{Name: "dev"}}, {Space: people.Space{Name: "Ops"}}}
	for l, want := range map[place.StoreLayout][]string{place.OneStore: {"spaces/dev", "spaces/Ops"}, place.SpaceStores: {"dev", "Ops"}} {
		rows := spaceRows(l, shown, nil)
		if len(rows) != 2 || rows[0].Folder != want[0] || rows[1].Folder != want[1] {
			t.Errorf("layout %d: %+v, want folders %v", l, rows, want)
		}
	}
}
