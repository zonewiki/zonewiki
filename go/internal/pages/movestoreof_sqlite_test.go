package pages

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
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

// On SQLite a page renamed from main to dev is one commit in the one
// store (format 1-3's contract), its words naming both spaces as the
// move says them; the store lands them with every space's name taken out
// (its write rule, otherStoresNamed), and bob, who reads main alone,
// reads no word of dev in it as the doors show it (PageLog, CommitSaid),
// at the old name or the new.
func TestOnSQLiteAMoveBetweenSpacesHidesTheOtherAtTheDoor(t *testing.T) {
	cn := writersOnSQLite(t)
	if err := cn.StartFolder(cn.Settings()); err != nil {
		t.Fatal(err)
	}
	withGroups(t, cn, nil, "alice:dev", "bob")
	writersLand(t, cn, "alice", "main/a.md", "# A\n", false)
	writersLand(t, cn, "alice", "dev/x.md", "# X\n", false)
	if err := movedAcrossRename(t, cn, "main/a", "dev/a"); err != nil {
		t.Fatalf("the move: %v", err)
	}
	log, err := cn.PageLog(access.AsUser("alice"), false, filepath.Join(cn.Cfg.Data, "dev", "a.md"))
	if err != nil || len(log) == 0 {
		t.Fatalf("dev/a's history: %v, %d rows", err, len(log))
	}
	if stored := movedAcrossHeadOf(t, cn, "", log[0].Sha); strings.Contains(stored, "main/") || strings.Contains(stored, "dev/") {
		t.Errorf("the move's commit says %q, want no space's name (the store's write rule)", stored)
	}
	for _, path := range []string{"main/a.md", "dev/a.md"} {
		if msg, label := moveRowsNewest(t, cn, "bob", path); strings.Contains(msg, "dev/") || strings.Contains(label, "dev/") {
			t.Errorf("bob reads %s's newest row %q (%q), naming dev", path, msg, label)
		}
	}
}
