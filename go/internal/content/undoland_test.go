package content

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
)

// undoLandPages: a wiki whose last commit changed a/one, b/two and
// c/three (from "# N\n" to "# N\n\nChanged.\n"), alice's both; its sha.
func undoLandPages(t *testing.T) (*Content, string) {
	t.Helper()
	cn := importOpContent(t)
	var paths []string
	for _, rel := range []string{"a/one.md", "b/two.md", "c/three.md"} {
		landFilesWrite(t, cn, rel, "# N\n")
		paths = append(paths, filepath.Join(cn.Cfg.Data, rel))
	}
	if err := cn.GitCommit("alice", "Create three", paths...); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"a/one.md", "b/two.md", "c/three.md"} {
		landFilesWrite(t, cn, rel, "# N\n\nChanged.\n")
	}
	if err := cn.GitCommit("alice", "Change three", paths...); err != nil {
		t.Fatal(err)
	}
	return cn, headSHA(t, cn)
}

// undoLandHolds: each of rels holds text.
func undoLandHolds(t *testing.T, cn *Content, text string, rels ...string) {
	t.Helper()
	for _, rel := range rels {
		if got, _ := moveDataFile(t, cn, rel); got != text {
			t.Errorf("%s holds %q, want %q", rel, got, text)
		}
	}
}

// An undo of three pages whose second can't be written (its folder
// refuses) leaves none of them written back: all or none (before B6.1c
// the first stayed written back, uncommitted).
func TestAnUndoOfPagesLeavesNoneWhereOneCantBeWritten(t *testing.T) {
	t.Parallel()
	cn, sha := undoLandPages(t)
	locked := filepath.Join(cn.Cfg.Data, "b")
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	if f, err := os.Create(filepath.Join(locked, "probe")); err == nil {
		f.Close()
		t.Skip("the folder's mode keeps nobody out here (root?)")
	}
	if _, err := cn.UndoChangesOp(access.AsUser("alice"), []string{sha}, "", nil); err == nil || pagefiles.WrittenAnyway(err) {
		t.Errorf("%v: want the write's error, nothing written", err)
	}
	undoLandHolds(t, cn, "# N\n\nChanged.\n", "a/one.md", "b/two.md", "c/three.md")
	if headSHA(t, cn) != sha {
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
	ask, err := cn.UndoAsked(alice, []string{sha})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := cn.PlanUndo(ask)
	if err != nil {
		t.Fatal(err)
	}
	const hand = "# N\n\nTyped by hand meanwhile.\n"
	landFilesWrite(t, cn, "b/two.md", hand)
	_, err = cn.ApplyUndo(alice, plan, "")
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict || err.Error() != msgUndoChangedSince.With("b/two").String() {
		t.Errorf("%v: want %q", err, msgUndoChangedSince.With("b/two"))
	}
	undoLandHolds(t, cn, hand, "b/two.md")
	undoLandHolds(t, cn, "# N\n\nChanged.\n", "a/one.md", "c/three.md")
	if headSHA(t, cn) != sha {
		t.Error("a commit made")
	}
}

// An undo that brings back a deleted page asks no room, as a restore
// doesn't (Storage limit: what is there can always be changed back):
// the page is back in a full wiki.
func TestAnUndoBringingBackADeletedPageAsksNoRoom(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	moveCommitText(t, cn, "alice", "gone.md", "# Gone\n\nA page that was deleted.\n", "Create gone")
	if _, err := cn.DeletePageOp(access.AsUser("alice"), "gone", ""); err != nil {
		t.Fatal(err)
	}
	s := *cn.Settings()
	s.StorageMax = usedKnown(t, cn, true) + 5
	cn.Current.Store(&s)
	if _, err := cn.UndoChangesOp(access.AsUser("alice"), []string{headSHA(t, cn)}, "", nil); err != nil {
		t.Errorf("the undo in a full wiki: %v", err)
	}
	undoLandHolds(t, cn, "# Gone\n\nA page that was deleted.\n", "gone.md")
}
