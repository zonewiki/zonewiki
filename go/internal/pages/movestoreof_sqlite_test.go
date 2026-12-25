package pages

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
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
	accesstest.Groups(t, cn.Access, nil, "alice:dev")
	accesstest.LandEdit(t, cn.Access, "alice", "main/a.md", "# A\n", false)
	accesstest.LandEdit(t, cn.Access, "alice", "dev/x.md", "# X\n", false)
	if err := movedAcrossRename(t, cn, "main/a", "dev/a"); err != nil {
		t.Fatalf("the move: %v", err)
	}
	if got := accesstest.Text(cn.Access, "dev/a.md"); !strings.Contains(got, "# A") {
		t.Errorf("dev/a holds %q, want the page", got)
	}
	if got := accesstest.Text(cn.Access, "main/a.md"); got != "" {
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
		err := cn.historyAcrossRefused(m[0], m[1])
		if _, ok := refusal.RefusalOf(err); !ok {
			t.Errorf("%s to %s: %v, want a refusal", m[0], m[1], err)
		}
	}
	if err := cn.historyAcrossRefused("main/a", "dev/a"); err != nil {
		t.Errorf("main/a to dev/a: %v, want none", err)
	}
}

// On SQLite a page renamed from main to dev is one commit in the one
// store (format 1-3's contract), its words naming both spaces as the
// move says them, stored as written (the store keeps every space: no
// other store's names to take out); alice, who reads both, reads them
// so, and bob, who reads main alone, reads no word of dev in it as the
// doors show it (PageLog, CommitSaid), at the old name or the new.
func TestOnSQLiteAMoveBetweenSpacesHidesTheOtherAtTheDoor(t *testing.T) {
	cn := writersOnSQLite(t)
	if err := cn.StartFolder(cn.Settings()); err != nil {
		t.Fatal(err)
	}
	accesstest.Groups(t, cn.Access, nil, "alice:dev", "bob")
	accesstest.LandEdit(t, cn.Access, "alice", "main/a.md", "# A\n", false)
	accesstest.LandEdit(t, cn.Access, "alice", "dev/x.md", "# X\n", false)
	if err := movedAcrossRename(t, cn, "main/a", "dev/a"); err != nil {
		t.Fatalf("the move: %v", err)
	}
	log, err := cn.PageLog(access.AsUser("alice"), false, filepath.Join(cn.Cfg.Data, "dev", "a.md"))
	if err != nil || len(log) == 0 {
		t.Fatalf("dev/a's history: %v, %d rows", err, len(log))
	}
	const said = "Rename main/a to dev/a"
	if stored := movedAcrossHeadOf(t, cn, "", log[0].Sha); stored != said {
		t.Errorf("the move's commit says %q, want %q as written", stored, said)
	}
	if msg, _ := moveRowsNewest(t, cn, "alice", "dev/a.md"); msg != said {
		t.Errorf("alice reads dev/a's newest row %q, want %q", msg, said)
	}
	for _, path := range []string{"main/a.md", "dev/a.md"} {
		if msg, label := moveRowsNewest(t, cn, "bob", path); strings.Contains(msg, "dev/") || strings.Contains(label, "dev/") {
			t.Errorf("bob reads %s's newest row %q (%q), naming dev", path, msg, label)
		}
	}
}

// storeOfNewestSaid: the whole stored message of the newest version of
// the page rel in SQLite's one store, as alice's history finds it.
func storeOfNewestSaid(t *testing.T, cn *Pages, rel string) string {
	t.Helper()
	log, err := cn.PageLog(access.AsUser("alice"), false, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
	if err != nil || len(log) == 0 {
		t.Fatalf("%s's history: %v, %d rows", rel, err, len(log))
	}
	return movedAcrossHeadOf(t, cn, "", log[0].Sha)
}

// storeOfWiki: SQLite on the new paths, alice in dev, her home's page p
// linking to b.
func storeOfWiki(t *testing.T) *Pages {
	t.Helper()
	cn := writersOnSQLite(t)
	if err := cn.StartFolder(cn.Settings()); err != nil {
		t.Fatal(err)
	}
	accesstest.Groups(t, cn.Access, nil, "alice:dev", "bob")
	accesstest.LandEdit(t, cn.Access, "alice", "main/b.md", "# B\n", false)
	accesstest.LandEdit(t, cn.Access, "alice", "dev/b.md", "# B\n", false)
	accesstest.LandEdit(t, cn.Access, "alice", "~/alice/home/p.md", "# P\n\nSee [[/main/b]].\n", false)
	return cn
}

// On SQLite, where every space is in the one store, the words of a
// re-point and of a relink are still asked of spaces (place.StoreOf):
// a page of alice's home whose link follows main/b into dev, and one
// relinked to dev's page, land in words that name nothing of dev.
func TestOnSQLiteLinksAcrossSpacesAreSaidAsAnotherSpace(t *testing.T) {
	cn := storeOfWiki(t)
	ph, alice := sharedtest.HoldPages(t, cn), access.AsUser("alice")
	if _, _, err := cn.RenamePageOp(ph, alice, "main/b", "dev/c", "", yesTo(cn, alice, "main/b", "dev/c")); err != nil {
		t.Fatalf("the move: %v", err)
	}
	if got := storeOfNewestSaid(t, cn, "~/alice/home/p.md"); !strings.HasPrefix(got, commitwords.MovedLinksPointed.Words()) {
		t.Errorf("the re-point says %q, want %q", got, commitwords.MovedLinksPointed.Say())
	}
	accesstest.LandEdit(t, cn.Access, "alice", "~/alice/home/q.md", "# Q\n\nSee [[b]].\n", false)
	if err := cn.pointLinksOp(ph, alice, "~/alice/home/q", "~/alice/home/b", "dev/b"); err != nil {
		t.Fatalf("the relink: %v", err)
	}
	if got := storeOfNewestSaid(t, cn, "~/alice/home/q.md"); !strings.HasPrefix(got, commitwords.LinkedToOtherSpace.Words()) {
		t.Errorf("the relink says %q, want %q", got, commitwords.LinkedToOtherSpace.Say())
	}
}
