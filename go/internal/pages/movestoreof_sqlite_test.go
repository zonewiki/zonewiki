package pages

import (
	"strings"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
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

// On SQLite, a move to a name no space keeps (one under spaces/, the
// spaces' own folder) is refused by the move's own checks, before its
// question and before anything is committed: a rel in no store is
// never "in one store" with a space's, though both keys are "".
func TestOnSQLiteAMoveToNoSpaceIsRefusedFirst(t *testing.T) {
	cn := writersOnSQLite(t)
	if err := cn.StartFolder(cn.Settings()); err != nil {
		t.Fatal(err)
	}
	for _, m := range [][2]string{{"main/a", "spaces/a"}, {"spaces/a", "main/a"}} {
		err := cn.HistoryAcrossRefused(m[0], m[1])
		if _, ok := refusal.RefusalOf(err); !ok {
			t.Errorf("%s to %s: %v, want a refusal", m[0], m[1], err)
		}
	}
	if err := cn.HistoryAcrossRefused("main/a", "dev/a"); err != nil {
		t.Errorf("main/a to dev/a: %v, want none", err)
	}
}
