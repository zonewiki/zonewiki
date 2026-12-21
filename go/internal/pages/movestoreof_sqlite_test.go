package pages

import (
	"strings"
	"testing"
	"zonewiki/internal/place"
)

// On SQLite, which keeps the wiki whole in its one store "", a page
// renamed from main's space to dev's moves within that store: it lands,
// never refused as a move to a store the wiki doesn't have (the store's
// StoreOf, not the layout's place.StoreOf, says where a rel is kept).
func TestOnSQLiteAPageMovesFromMainToDev(t *testing.T) {
	cn := writersOnSQLite(t)
	if err := cn.StartFolder(cn.Settings()); err != nil {
		t.Fatal(err)
	}
	if l := cn.Layout(); l != place.SpaceStores {
		t.Fatalf("layout %v, want the new paths", l)
	}
	withGroups(t, cn, nil, "alice:dev")
	writersLand(t, cn, "alice", "main/a.md", "# A\n", false)
	writersLand(t, cn, "alice", "dev/x.md", "# X\n", false)
	if err := movedAcrossRename(t, cn, "main/a", "dev/a"); err != nil {
		t.Fatalf("the move: %v", err)
	}
	if got := storePage(cn, "dev/a.md"); !strings.Contains(got, "# A") {
		t.Errorf("dev/a holds %q, want the page", got)
	}
	if got := storePage(cn, "main/a.md"); got != "" {
		t.Errorf("main/a is still there: %q", got)
	}
}
