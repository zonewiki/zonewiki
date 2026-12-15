package content

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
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
	return storeLand(t, cn, "alice", msg, texts)
}

// undoHistoryRefused: alice's undo of shas is refused (with kind, where
// not 0), and each of rels still holds what it held.
func undoHistoryRefused(t *testing.T, cn *Content, kind refusal.Refusal, shas []string, rels ...string) error {
	t.Helper()
	held := map[string]string{}
	for _, rel := range rels {
		held[rel], _ = storeRead(cn, rel)
	}
	_, err := cn.UndoChangesOp(access.AsUser("alice"), shas, "", nil)
	if err == nil {
		t.Errorf("undo of %v done", shas)
	} else if r, _ := refusal.RefusalOf(err); kind != 0 && r.Kind != kind {
		t.Errorf("undo of %v: %v (kind %v), want kind %v", shas, err, r.Kind, kind)
	}
	for _, rel := range rels {
		if got, _ := storeRead(cn, rel); got != held[rel] {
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
	undoHistoryCommit(t, cn, "Create", map[string]string{"p.md": "# P\n\none\n", "q.md": "# Q\n\none\n"})
	c2 := undoHistoryCommit(t, cn, "Save p", map[string]string{"p.md": "# P\n\ntwo\n"})
	undoHistoryCommit(t, cn, "Save q", map[string]string{"q.md": "# Q\n\ntwo\n"})
	c4 := undoHistoryCommit(t, cn, "Save q", map[string]string{"q.md": "# Q\n\nthree\n"})
	if _, err := cn.UndoChangesOp(access.AsUser("alice"), []string{c2, c4}, "", nil); err != nil {
		t.Fatal(err)
	}
	undoLandHolds(t, cn, "# P\n\none\n", "p.md")
	undoLandHolds(t, cn, "# Q\n\ntwo\n", "q.md")
}

// A change that moved a page is refused as a move (its files a removal
// and an addition), a merge as no change, and one with a file alice
// doesn't see (bob's private page) as no change: none of them undone.
func TestUndoHistoryRefusesAMoveAMergeAndAHiddenFile(t *testing.T) {
	storeOnDiskOnly(t, "a move and a merge made with git commands")
	t.Parallel()
	cn := importOpContent(t)
	undoHistoryCommit(t, cn, "Create", map[string]string{"p.md": "# P\n", "s.md": "# S\n"})
	changesLogGit(t, cn, "mv", "p.md", "r.md")
	changesLogGit(t, cn, "commit", "-q", "-m", "Rename p")
	moved := headSHA(t, cn)
	if err := undoHistoryRefused(t, cn, 0, []string{moved}, "r.md"); err == nil || err.Error() != pages.MsgUndoMovedPage.With(moved[:7]).String() {
		t.Errorf("move: %v", err)
	}

	changesLogGit(t, cn, "checkout", "-q", "-b", "side")
	undoHistoryCommit(t, cn, "Side", map[string]string{"side.md": "# Side\n"})
	changesLogGit(t, cn, "checkout", "-q", "-")
	undoHistoryCommit(t, cn, "Main", map[string]string{"s.md": "# S\n\nmain\n"})
	changesLogGit(t, cn, "merge", "-q", "--no-ff", "-m", "Merge side", "side")
	undoHistoryRefused(t, cn, refusal.RefusedNotFound, []string{headSHA(t, cn)}, "side.md", "s.md")

	both := undoHistoryCommit(t, cn, "Both", map[string]string{"s.md": "# S\n\nboth\n", "spaces/~/bob/x.md": "# X\n"})
	undoHistoryRefused(t, cn, refusal.RefusedNotFound, []string{both}, "s.md", "spaces/~/bob/x.md")
}

// undoHistoryMany: a wiki whose last commit changed UndoBatch+1 pages
// (n00.md …), each from "# N\n" to "# N\n\nChanged.\n"; it and the rels.
func undoHistoryMany(t *testing.T) (*Content, string, []string) {
	t.Helper()
	cn := importOpContent(t)
	first, second := map[string]string{}, map[string]string{}
	var rels []string
	for i := range pages.UndoBatch + 1 {
		rel := fmt.Sprintf("n%02d.md", i)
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
		if _, err := cn.UndoChangesOp(access.AsUser("alice"), []string{sha}, "", nil); err != nil {
			t.Fatal(err)
		}
		undoLandHolds(t, cn, "# N\n", rels...)
	})
	t.Run("changed since", func(t *testing.T) {
		t.Parallel()
		cn, sha, rels := undoHistoryMany(t)
		undoHistoryCommit(t, cn, "Later", map[string]string{"n07.md": "# N\n\nLater.\n"})
		if err := undoHistoryRefused(t, cn, refusal.RefusedConflict, []string{sha}, rels...); err != nil && err.Error() != pages.MsgUndoChangedSince.With("n07").String() {
			t.Errorf("%v", err)
		}
	})
	t.Run("not committed", func(t *testing.T) {
		t.Parallel()
		storeOnDiskOnly(t, "a page's text on disk not committed to git")
		cn, sha, rels := undoHistoryMany(t)
		if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "n05.md"), []byte("# N\n\nOn disk.\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		if err := undoHistoryRefused(t, cn, refusal.RefusedConflict, []string{sha}, rels...); err != nil && err.Error() != pages.MsgUndoPageUncommitted.With("n05").String() {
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
		failingGit(t, "status")
		undoHistoryRefused(t, cn, 0, []string{sha}, rels...)
	})
	t.Run("batch log", func(t *testing.T) {
		cn, sha, _ := undoHistoryMany(t)
		failingGit(t, "--date-order")
		if since, set, err := cn.UndoLookups([]string{sha}, pages.UndoBatch+1); err == nil {
			t.Errorf("no error: %v %v", since, set)
		}
	})
	t.Run("latest log", func(t *testing.T) {
		cn := importOpContent(t)
		undoHistoryCommit(t, cn, "Create", map[string]string{"p.md": "# P\n"})
		sha := undoHistoryCommit(t, cn, "Save", map[string]string{"p.md": "# P\n\ntwo\n"})
		failingGit(t, "--date-order")
		if err := undoHistoryRefused(t, cn, 0, []string{sha}, "p.md"); err == nil || err.Error() != pages.MsgUndoTooOld.With(sha[:7], history.UndoWindow).String() {
			t.Errorf("not refused as too old: %v", err)
		}
	})
	t.Run("page log", func(t *testing.T) {
		cn := importOpContent(t)
		undoHistoryCommit(t, cn, "Create", map[string]string{"p.md": "# P\n"})
		sha := undoHistoryCommit(t, cn, "Save", map[string]string{"p.md": "# P\n\ntwo\n"})
		failingGit(t, "p.md")
		undoHistoryRefused(t, cn, 0, []string{sha}, "p.md")
	})
	t.Run("page text", func(t *testing.T) {
		cn := importOpContent(t)
		parent := undoHistoryCommit(t, cn, "Create", map[string]string{"p.md": "# P\n"})
		sha := undoHistoryCommit(t, cn, "Save", map[string]string{"p.md": "# P\n\ntwo\n"})
		failingGit(t, parent+"^{commit}:p.md")
		undoHistoryRefused(t, cn, refusal.RefusedConflict, []string{sha}, "p.md")
	})
	t.Run("upload", func(t *testing.T) {
		cn := importOpContent(t)
		rel := "spaces/~/alice/_assets/x.bin"
		parent := undoHistoryCommit(t, cn, "Upload", map[string]string{rel: "one\r\n"})
		sha := undoHistoryCommit(t, cn, "Upload again", map[string]string{rel: "two\r\n"})
		failingGit(t, parent+"^{commit}:"+rel)
		undoHistoryRefused(t, cn, refusal.RefusedConflict, []string{sha}, rel)
	})
	t.Run("task file", func(t *testing.T) {
		cn := importOpContent(t)
		first := newTestTask(t, cn, "alice", "first", false)
		parent := headSHA(t, cn)
		second := newTestTask(t, cn, "alice", "second", false)
		sha := headSHA(t, cn)
		rel := undoHistoryTaskFile(t, cn, sha, "second")
		failingGit(t, parent+"^{commit}:"+rel)
		undoHistoryRefused(t, cn, refusal.RefusedConflict, []string{sha}, rel)
		if open := openByID(cn, "alice"); open[first.ID] == nil || open[second.ID] == nil {
			t.Errorf("first open %v, second open %v", open[first.ID] != nil, open[second.ID] != nil)
		}
	})
}

// undoHistoryTaskFile: the task file the commit sha changed that holds
// a task titled title there.
func undoHistoryTaskFile(t *testing.T, cn *Content, sha, title string) string {
	t.Helper()
	for _, rel := range strings.Split(changesLogGit(t, cn, "show", "--name-only", "--format=", sha), "\n") {
		if strings.Contains(changesLogGit(t, cn, "show", sha+":"+rel), title) {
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
	rel := "spaces/~/alice/_assets/x.bin"
	undoHistoryCommit(t, cn, "Upload", map[string]string{rel: "one\r\n"})
	sha := undoHistoryCommit(t, cn, "Upload again", map[string]string{rel: "two\r\n"})
	if _, err := cn.UndoChangesOp(access.AsUser("alice"), []string{sha}, "", nil); err != nil {
		t.Fatal(err)
	}
	undoLandHolds(t, cn, "one\r\n", rel)
}

// The task undo's order of the latest versions, and a task file as the
// newest version has it, are an error where the history can't give them
// (never no versions, never a file new since); a task file not in the
// newest version is "" and ok. It changes PATH: no t.Parallel().
func TestUndoHistoryTaskReadsFailClosed(t *testing.T) {
	storeOnDiskOnly(t, "the task file at git's HEAD, and git's reads failing; SQLite's case: TestOnSQLiteUndoHistoryTaskReadsFailClosed")
	cn := importOpContent(t)
	newTestTask(t, cn, "alice", "first", false)
	sha := headSHA(t, cn)
	rel := undoHistoryTaskFile(t, cn, sha, "first")
	if at, err := cn.UndoOrder(); err != nil || at[sha] != 0 {
		t.Fatalf("%v %v", at, err)
	}
	if text, ok := cn.TaskFileAtHead(rel); !ok || !strings.Contains(text, "first") {
		t.Fatalf("%q: %q %v", rel, text, ok)
	}
	if text, ok := cn.TaskFileAtHead("_tasks/none.json"); !ok || text != "" {
		t.Errorf("a file new since: %q %v", text, ok)
	}
	t.Run("log", func(t *testing.T) {
		failingGit(t, "--date-order")
		if at, err := cn.UndoOrder(); err == nil {
			t.Errorf("no error: %v", at)
		}
	})
	t.Run("text", func(t *testing.T) {
		failingGit(t, "cat-file")
		if text, ok := cn.TaskFileAtHead(rel); ok {
			t.Errorf("read: %q", text)
		}
	})
}
