package content

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
)

// undoLandPages: a wiki whose last commit changed a/one, b/two and
// c/three (from "# N\n" to "# N\n\nChanged.\n"), alice's both; its sha.
func undoLandPages(t *testing.T) (*Content, string) {
	t.Helper()
	cn := importOpContent(t)
	texts := func(text string) map[string]*string {
		return map[string]*string{"main/a/one.md": &text, "main/b/two.md": &text, "main/c/three.md": &text}
	}
	storeLand(t, cn, "alice", "Create three", texts("# N\n"))
	return cn, storeLand(t, cn, "alice", "Change three", texts("# N\n\nChanged.\n"))
}

// undoLandHolds: each of rels holds text.
func undoLandHolds(t *testing.T, cn *Content, text string, rels ...string) {
	t.Helper()
	for _, rel := range rels {
		if got, _ := storeRead(cn, rel); got != text {
			t.Errorf("%s holds %q, want %q", rel, got, text)
		}
	}
}

// An undo of three pages whose second can't be written (its folder
// refuses) leaves none of them written back: all or none (before B6.1c
// the first stayed written back, uncommitted).
func TestAnUndoOfPagesLeavesNoneWhereOneCantBeWritten(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "a folder whose mode refuses a write; SQLite's case: TestOnSQLiteAnUndoOfPagesLeavesNoneWhereItsLandingFails")
	cn, sha := undoLandPages(t)
	locked := filepath.Join(cn.Cfg.Data, "main", "b")
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	if f, err := os.Create(filepath.Join(locked, "probe")); err == nil {
		f.Close()
		t.Skip("the folder's mode keeps nobody out here (root?)")
	}
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtMain(t, cn, sha), "", nil); err == nil || pagefiles.WrittenAnyway(err) {
		t.Errorf("%v: want the write's error, nothing written", err)
	}
	undoLandHolds(t, cn, "# N\n\nChanged.\n", "main/a/one.md", "main/b/two.md", "main/c/three.md")
	if storeHead(t, cn) != sha {
		t.Error("a commit made")
	}
}

// An undo rests on its plan's read of each page: one changed by hand
// after it is not written over, the undo refused as changed since,
// nothing of it written.
func TestAnUndoRefusesAPageChangedAfterItsPlan(t *testing.T) {
	t.Parallel()
	cn, sha := undoLandPages(t)
	alice := access.AsUser("alice")
	ask, err := cn.UndoAsked(alice, versionAtMain(t, cn, sha))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := cn.PlanUndo(ask)
	if err != nil {
		t.Fatal(err)
	}
	const hand = "# N\n\nTyped by hand meanwhile.\n"
	storeByHand(t, cn, "main/b/two.md", plaintest.TextPtr(hand))
	sha = storeHead(t, cn) // the hand edit's, where the store keeps it as a version
	ph := sharedtest.HoldPages(t, cn)
	_, err = cn.ApplyUndo(ph, alice, plan, "")
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict || err.Error() != pages.MsgUndoChangedSince.With("main/b/two").String() {
		t.Errorf("%v: want %q", err, pages.MsgUndoChangedSince.With("main/b/two"))
	}
	undoLandHolds(t, cn, hand, "main/b/two.md")
	undoLandHolds(t, cn, "# N\n\nChanged.\n", "main/a/one.md", "main/c/three.md")
	if storeHead(t, cn) != sha {
		t.Error("a commit made")
	}
}

// An undo that brings back a deleted page asks no room, as a restore
// doesn't (Storage limit: what is there can always be changed back):
// the page is back in a full wiki.
func TestAnUndoBringingBackADeletedPageAsksNoRoom(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	storeLand(t, cn, "alice", "Create gone", map[string]*string{"main/gone.md": plaintest.TextPtr("# Gone\n\nA page that was deleted.\n")})
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.DeletePageOp(ph, access.AsUser("alice"), "main/gone", ""); err != nil {
		t.Fatal(err)
	}
	s := *cn.Settings()
	s.StorageMax = usedKnown(t, cn, true) + 5
	cn.Current.Store(&s)
	if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtMain(t, cn, storeHead(t, cn)), "", nil); err != nil {
		t.Errorf("the undo in a full wiki: %v", err)
	}
	undoLandHolds(t, cn, "# Gone\n\nA page that was deleted.\n", "main/gone.md")
}
