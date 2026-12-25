package content

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pages"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// The undo reads its changes, their files, what changed each since and
// the texts before them from the history (storage.History: Change, Log,
// TextAt, OpenAt, Unversioned), with the answers the store's GitShow,
// GitBlob, CommitChanges, HistorySince and UncommittedSet (since removed)
// gave before.

// undoHistoryCommit: files (rel: text) written and committed by alice
// with msg; the commit.
func undoHistoryCommit(t *testing.T, cn *Content, msg string, files map[string]string) string {
	t.Helper()
	texts := map[string]*string{}
	for rel, text := range files {
		texts[rel] = &text
	}
	return accesstest.Land(t, cn.Access, "alice", msg, texts)
}

// undoHistoryRefused: alice's undo of shas (versions of the store that
// keeps rels[0]) is refused (with kind, where not 0), and each of rels
// still holds what it held.
func undoHistoryRefused(t *testing.T, ph shared.PagesHeld, cn *Content, kind refusal.Refusal, shas []string, rels ...string) error {
	t.Helper()
	held := map[string]string{}
	for _, rel := range rels {
		held[rel], _ = accesstest.Read(cn.Access, rel)
	}
	_, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtOf(t, cn, rels[0], shas...), "", nil)
	if err == nil {
		t.Errorf("undo of %v done", shas)
	} else if r, _ := refusal.RefusalOf(err); kind != 0 && r.Kind != kind {
		t.Errorf("undo of %v: %v (kind %v), want kind %v", shas, err, r.Kind, kind)
	}
	for _, rel := range rels {
		if got, _ := accesstest.Read(cn.Access, rel); got != held[rel] {
			t.Errorf("%s written: %q, was %q", rel, got, held[rel])
		}
	}
	return err
}

// Two changes undone together put each page back as it was before its
// own change, not before the other's: q is before its change c4 as c3
// left it, not as before p's change c2.
func TestUndoHistoryPutsBackTheTextBeforeEachChange(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	undoHistoryCommit(t, cn, "Create", map[string]string{"main/p.md": "# P\n\none\n", "main/q.md": "# Q\n\none\n"})
	c2 := undoHistoryCommit(t, cn, "Save p", map[string]string{"main/p.md": "# P\n\ntwo\n"})
	undoHistoryCommit(t, cn, "Save q", map[string]string{"main/q.md": "# Q\n\ntwo\n"})
	c4 := undoHistoryCommit(t, cn, "Save q", map[string]string{"main/q.md": "# Q\n\nthree\n"})
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtMain(t, cn, c2, c4), "", nil); err != nil {
		t.Fatal(err)
	}
	undoLandHolds(t, cn, "# P\n\none\n", "main/p.md")
	undoLandHolds(t, cn, "# Q\n\ntwo\n", "main/q.md")
}

// A change that moved a page is refused as a move (its files a removal
// and an addition), a merge as no change, and one of a file alice
// doesn't see (bob's home page, a commit of his store alone) as no
// change: none of them undone.
func TestUndoHistoryRefusesAMoveAMergeAndAHiddenFile(t *testing.T) {
	storeOnDiskOnly(t, "a move and a merge made with git commands")
	t.Parallel()
	cn := importOpContent(t)
	undoHistoryCommit(t, cn, "Create", map[string]string{"main/p.md": "# P\n", "main/s.md": "# S\n"})
	r5GitOut(t, cn, "mv", "p.md", "r.md")
	r5GitOut(t, cn, "commit", "-q", "-m", "Rename p")
	moved := accesstest.HeadSHA(t, cn.Access)
	ph := sharedtest.HoldPages(t, cn)
	if err := undoHistoryRefused(t, ph, cn, 0, []string{moved}, "main/r.md"); err == nil || err.Error() != pages.MsgUndoMovedPage.With(versionAtText(t, cn, "main/r.md", moved[:7])).String() {
		t.Errorf("move: %v", err)
	}

	r5GitOut(t, cn, "checkout", "-q", "-b", "side")
	undoHistoryCommit(t, cn, "Side", map[string]string{"main/side.md": "# Side\n"})
	r5GitOut(t, cn, "checkout", "-q", "-")
	undoHistoryCommit(t, cn, "Main", map[string]string{"main/s.md": "# S\n\nmain\n"})
	r5GitOut(t, cn, "merge", "-q", "--no-ff", "-m", "Merge side", "side")
	undoHistoryRefused(t, ph, cn, refusal.RefusedNotFound, []string{accesstest.HeadSHA(t, cn.Access)}, "main/side.md", "main/s.md")

	storetest.GitOn(t, cn.Store, storage.StoreKey(layouttest.Own("bob"))) // a commit is one store's: bob's home's alone
	hidden := undoHistoryCommit(t, cn, "Hidden", map[string]string{layouttest.Own("bob", "x.md"): "# X\n"})
	undoHistoryRefused(t, ph, cn, refusal.RefusedNotFound, []string{hidden}, layouttest.Own("bob", "x.md"))
}

// undoHistoryMany: a wiki whose last commit changed UndoBatch+1 pages
// (n00.md …), each from "# N\n" to "# N\n\nChanged.\n"; it and the rels.
func undoHistoryMany(t *testing.T) (*Content, string, []string) {
	t.Helper()
	cn := importOpContent(t)
	first, second := map[string]string{}, map[string]string{}
	var rels []string
	for i := range pages.UndoBatch + 1 {
		rel := fmt.Sprintf("main/n%02d.md", i)
		rels = append(rels, rel)
		first[rel], second[rel] = "# N\n", "# N\n\nChanged.\n"
	}
	undoHistoryCommit(t, cn, "Create many", first)
	return cn, undoHistoryCommit(t, cn, "Change many", second), rels
}

// An undo of more than UndoBatch pages asks the history once for what
// changed each since and what isn't committed: all put back; refused
// where one was changed by a later commit, or holds an edit not
// committed (nothing written either way).
func TestUndoHistoryOfManyPagesAsksTheHistoryOnce(t *testing.T) {
	t.Parallel()
	t.Run("done", func(t *testing.T) {
		t.Parallel()
		cn, sha, rels := undoHistoryMany(t)
		ph := sharedtest.HoldPages(t, cn)
		if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtMain(t, cn, sha), "", nil); err != nil {
			t.Fatal(err)
		}
		undoLandHolds(t, cn, "# N\n", rels...)
	})
	t.Run("changed since", func(t *testing.T) {
		t.Parallel()
		cn, sha, rels := undoHistoryMany(t)
		undoHistoryCommit(t, cn, "Later", map[string]string{"main/n07.md": "# N\n\nLater.\n"})
		ph := sharedtest.HoldPages(t, cn)
		if err := undoHistoryRefused(t, ph, cn, refusal.RefusedConflict, []string{sha}, rels...); err != nil && err.Error() != pages.MsgUndoChangedSince.With("main/n07").String() {
			t.Errorf("%v", err)
		}
	})
	t.Run("not committed", func(t *testing.T) {
		t.Parallel()
		storeOnDiskOnly(t, "a page's text on disk not committed to git")
		cn, sha, rels := undoHistoryMany(t)
		if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "main", "n05.md"), []byte("# N\n\nOn disk.\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		ph := sharedtest.HoldPages(t, cn)
		if err := undoHistoryRefused(t, ph, cn, refusal.RefusedConflict, []string{sha}, rels...); err != nil && err.Error() != pages.MsgUndoPageUncommitted.With("main/n05").String() {
			t.Errorf("%v", err)
		}
	})
}

// Where the history can't say, the undo is refused and writes nothing:
// what isn't committed (git status failing), what changed since (a log
// failing: the latest versions', the batch's, and one page's), the text before (a damaged
// object: a page's, an upload's, a task file's); never read as nothing
// uncommitted, nothing changed since, or an empty text. It changes PATH:
// no t.Parallel().
func TestUndoHistoryFailedReadRefuses(t *testing.T) {
	storeOnDiskOnly(t, "git's reads failing (a failing git on PATH); SQLite's case: TestOnSQLiteUndoHistoryFailedReadRefuses")
	t.Run("status", func(t *testing.T) {
		cn, sha, rels := undoHistoryMany(t)
		plaintest.FailingGit(t, "status")
		ph := sharedtest.HoldPages(t, cn)
		undoHistoryRefused(t, ph, cn, 0, []string{sha}, rels...)
	})
	t.Run("batch log", func(t *testing.T) {
		cn, sha, rels := undoHistoryMany(t)
		plaintest.FailingGit(t, "--date-order")
		if since, set, err := cn.UndoLookups("", []string{sha}, rels); err == nil {
			t.Errorf("no error: %v %v", since, set)
		}
	})
	t.Run("latest log", func(t *testing.T) {
		cn := importOpContent(t)
		undoHistoryCommit(t, cn, "Create", map[string]string{"main/p.md": "# P\n"})
		sha := undoHistoryCommit(t, cn, "Save", map[string]string{"main/p.md": "# P\n\ntwo\n"})
		plaintest.FailingGit(t, "--date-order")
		ph := sharedtest.HoldPages(t, cn)
		if err := undoHistoryRefused(t, ph, cn, 0, []string{sha}, "main/p.md"); err == nil || err.Error() != pages.MsgUndoTooOld.With(versionAtText(t, cn, "main/p.md", sha[:7]), "its space's", history.UndoWindow).String() {
			t.Errorf("not refused as too old: %v", err)
		}
	})
	t.Run("page log", func(t *testing.T) {
		cn := importOpContent(t)
		undoHistoryCommit(t, cn, "Create", map[string]string{"main/p.md": "# P\n"})
		sha := undoHistoryCommit(t, cn, "Save", map[string]string{"main/p.md": "# P\n\ntwo\n"})
		plaintest.FailingGit(t, "p.md")
		ph := sharedtest.HoldPages(t, cn)
		undoHistoryRefused(t, ph, cn, 0, []string{sha}, "main/p.md")
	})
	t.Run("page text", func(t *testing.T) {
		cn := importOpContent(t)
		parent := undoHistoryCommit(t, cn, "Create", map[string]string{"main/p.md": "# P\n"})
		sha := undoHistoryCommit(t, cn, "Save", map[string]string{"main/p.md": "# P\n\ntwo\n"})
		plaintest.FailingGit(t, parent+"^{commit}:p.md")
		ph := sharedtest.HoldPages(t, cn)
		undoHistoryRefused(t, ph, cn, refusal.RefusedConflict, []string{sha}, "main/p.md")
	})
	t.Run("upload", func(t *testing.T) {
		cn := importOpContent(t)
		rel := layouttest.Uploads(layouttest.Own("alice"), "x.bin")
		parent := undoHistoryCommit(t, cn, "Upload", map[string]string{rel: "one\r\n"})
		sha := undoHistoryCommit(t, cn, "Upload again", map[string]string{rel: "two\r\n"})
		_, inner := r5StoreOf(t, cn, rel)
		plaintest.FailingGit(t, parent+"^{commit}:"+inner)
		ph := sharedtest.HoldPages(t, cn)
		undoHistoryRefused(t, ph, cn, refusal.RefusedConflict, []string{sha}, rel)
	})
	t.Run("task file", func(t *testing.T) {
		cn := importOpContent(t)
		ph := sharedtest.HoldPages(t, cn)
		first := newTestTask(t, ph, cn, "alice", "first", false)
		parent := accesstest.HeadSHA(t, cn.Access)
		second := newTestTask(t, ph, cn, "alice", "second", false)
		sha := accesstest.HeadSHA(t, cn.Access)
		inner := undoHistoryTaskFile(t, cn, sha, "second")
		plaintest.FailingGit(t, parent+"^{commit}:"+inner)
		undoHistoryRefused(t, ph, cn, refusal.RefusedConflict, []string{sha}, place.MainSpaceName+"/"+inner)
		if open := openByID(cn, "alice"); open[first.ID] == nil || open[second.ID] == nil {
			t.Errorf("first open %v, second open %v", open[first.ID] != nil, open[second.ID] != nil)
		}
	})
}

// undoHistoryTaskFile: the task file the commit sha (of main's store)
// changed that holds a task titled title there, its path in that store.
func undoHistoryTaskFile(t *testing.T, cn *Content, sha, title string) string {
	t.Helper()
	for _, rel := range strings.Split(r5GitOut(t, cn, "show", "--name-only", "--format=", sha), "\n") {
		if strings.Contains(r5GitOut(t, cn, "show", sha+":"+rel), title) {
			return rel
		}
	}
	t.Fatalf("no task file of %s holds %q", sha, title)
	return ""
}

// An upload is put back byte for byte (its CR LF kept), not as a page's
// text.
func TestUndoHistoryPutsBackAnUploadByteForByte(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	rel := layouttest.Uploads(layouttest.Own("alice"), "x.bin")
	undoHistoryCommit(t, cn, "Upload", map[string]string{rel: "one\r\n"})
	sha := undoHistoryCommit(t, cn, "Upload again", map[string]string{rel: "two\r\n"})
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtOf(t, cn, rel, sha), "", nil); err != nil {
		t.Fatal(err)
	}
	undoLandHolds(t, cn, "one\r\n", rel)
}
