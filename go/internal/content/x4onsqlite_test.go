package content

// The SQLite store's cases of tests git's store has through a mode, a
// broken .git or a failing git (OnDiskOnly there): the same reads failing
// through the store double of storesuite_x4_test.go, each answered as on
// git, never as "nothing there". Not parallel: x4OnSQLite sets the store's opener (storetest.UseStore).

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
)

// TestAnUndoOfPagesLeavesNoneWhereOneCantBeWritten on SQLite: the undo's
// landing fails; none of the pages is written back, and the error is the
// landing's, not "written anyway".
func TestOnSQLiteAnUndoOfPagesLeavesNoneWhereItsLandingFails(t *testing.T) {
	fault, _ := x4OnSQLite(t, "TestAnUndoOfPagesLeavesNoneWhereOneCantBeWritten")
	cn, sha := undoLandPages(t)
	*fault = x4Failing("Land")
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtMain(t, cn, sha), "", nil); err == nil || pagefiles.WrittenAnyway(err) {
		t.Errorf("%v: want the landing's error, nothing written", err)
	}
	*fault = nil
	undoLandHolds(t, cn, "# N\n\nChanged.\n", "main/a/one.md", "main/b/two.md", "main/c/three.md")
	if storeHead(t, cn) != sha {
		t.Error("a version made")
	}
}

// A task write, and an undo of one, whose landing fails loses no task
// and says it wasn't written (on git a refused commit leaves the write
// made: TestTaskWriteSaysItsCommitWasRefused; one Land on SQLite is all
// or none).
func TestOnSQLiteATaskWriteWhoseLandingFailsLosesNoTask(t *testing.T) {
	fault, _ := x4OnSQLite(t, "TestTaskWriteSaysItsCommitWasRefused")
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	first := newTestTask(t, ph, cn, "alice", "first", false)
	head := storeHead(t, cn)
	*fault = x4Failing("Land")
	data := jsonobj.Obj{}
	data.Set("title", "second")
	data.Set("list", "team")
	task, err := cn.CreateTask(alice, data, "Create task")
	if err == nil || pagefiles.WrittenAnyway(err) {
		t.Errorf("the write: %v; want its landing's error, not written", err)
	}
	if task != nil && openByID(cn, "alice")[task.ID] != nil {
		t.Error("the task is there")
	}
	if _, err := cn.UndoChangesOp(ph, alice, versionAtMain(t, cn, head), "", nil); err == nil || pagefiles.WrittenAnyway(err) {
		t.Errorf("the undo: %v; want its landing's error, not written", err)
	}
	*fault = nil
	if openByID(cn, "alice")[first.ID] == nil || storeHead(t, cn) != head {
		t.Error("the first task lost, or a version made")
	}
}

// x4UnversionedWiki: alice's version of p and q, then alice's draft of p
// and bob's of q: texts not yet in a version, each its writer's.
func x4UnversionedWiki(t *testing.T) *Content {
	t.Helper()
	cn := importOpContent(t)
	cn.PageStore()
	for _, rel := range []string{"main/p.md", "main/q.md"} {
		writersLand(t, cn, "alice", rel, "# "+rel+"\n", false)
	}
	writersLand(t, cn, "alice", "main/p.md", "# p.md\nchanged\n", true)
	writersLand(t, cn, "bob", "main/q.md", "# q.md\nchanged\n", true)
	return cn
}

// TestUnversionedFailedIsNeverAllCommitted and
// TestUncommittedEntriesSayAGitFailure on SQLite: the store's Unversioned
// fails.
func TestOnSQLiteUnversionedFailedIsNeverAllCommitted(t *testing.T) {
	fault, _ := x4OnSQLite(t, "TestUnversionedFailedIsNeverAllCommitted")
	at := func(cn *Content, rel string) string { return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)) }
	alice := access.AsUser("alice")
	for name, read := range map[string]func(ph shared.PagesHeld, cn *Content) (said string, err error){
		"CommitOthersDraft": func(ph shared.PagesHeld, cn *Content) (string, error) {
			return "", cn.CommitOthersDraft(ph, alice, "main/q", at(cn, "main/q.md"))
		},
		"CommitOthersDrafts": func(ph shared.PagesHeld, cn *Content) (string, error) {
			cn.ForgetDrafts("main/q.md")
			_, err := cn.CommitOthersDrafts(ph, alice, []string{at(cn, layouttest.Own("bob", "new.md"))}, nil)
			return "", err
		},
		"KeepPending": func(ph shared.PagesHeld, cn *Content) (string, error) {
			_, err := cn.KeepPending(ph, at(cn, "main/p.md"), "main/p")
			return "", err
		},
		"KeepPendingPages": func(ph shared.PagesHeld, cn *Content) (string, error) {
			_, err := cn.KeepPendingPages(ph, []string{at(cn, "main/p.md")}, "p")
			return "", err
		},
		"UncommittedEntries": func(ph shared.PagesHeld, cn *Content) (string, error) {
			_, err := cn.UncommittedEntries(access.AsUser("alice"))
			return "", err
		},
		"undo's file": func(ph shared.PagesHeld, cn *Content) (string, error) {
			_, err := pages.Uncommitted(nil).Has(cn.Pages, "main/p.md", at(cn, "main/p.md"))
			return "", err
		},
		"CommitDrafts": func(ph shared.PagesHeld, cn *Content) (string, error) {
			var err error
			said := plaintest.StderrOf(t, func() { err = cn.CommitDrafts(ph) })
			if !strings.Contains(said, "aren't committed") {
				return said, nil // the exit didn't say why it left the drafts
			}
			return said, err
		},
	} {
		t.Run(name, func(t *testing.T) {
			*fault = nil
			cn := x4UnversionedWiki(t)
			head := storeHead(t, cn)
			*fault = x4Failing("Unversioned")
			ph := sharedtest.HoldPages(t, cn)
			if said, err := read(ph, cn); err == nil {
				t.Errorf("the history failed, and %s went on as if nothing were uncommitted (said %q)", name, said)
			}
			*fault = nil
			if storeHead(t, cn) != head {
				t.Errorf("%s made a version while the history failed", name)
			}
		})
	}
}

// x4FailingAtRel: a fault failing the "At" reads of rel, any version's.
func x4FailingAtRel(rel string) x4Fault {
	return func(op, arg string) error {
		if op == "At" && strings.HasSuffix(arg, ":"+rel) {
			return errX4Unreadable
		}
		return nil
	}
}

// TestUndoHistoryFailedReadRefuses on SQLite: the store's reads failing;
// the undo refused, nothing written.
func TestOnSQLiteUndoHistoryFailedReadRefuses(t *testing.T) {
	fault, _ := x4OnSQLite(t, "TestUndoHistoryFailedReadRefuses")
	t.Run("unversioned", func(t *testing.T) {
		*fault = nil
		cn, sha, rels := undoHistoryMany(t)
		*fault = x4Failing("Unversioned")
		ph := sharedtest.HoldPages(t, cn)
		undoHistoryRefused(t, ph, cn, 0, []string{sha}, rels...)
	})
	t.Run("batch log", func(t *testing.T) {
		*fault = nil
		cn, sha, rels := undoHistoryMany(t)
		*fault = x4Failing("Log", "Changes")
		if since, set, err := cn.UndoLookups("", []string{sha}, rels); err == nil {
			t.Errorf("no error: %v %v", since, set)
		}
	})
	t.Run("latest log", func(t *testing.T) {
		*fault = nil
		cn := importOpContent(t)
		undoHistoryCommit(t, cn, "Create", map[string]string{"main/p.md": "# P\n"})
		sha := undoHistoryCommit(t, cn, "Save", map[string]string{"main/p.md": "# P\n\ntwo\n"})
		*fault = x4FailingOn("Log", "")
		ph := sharedtest.HoldPages(t, cn)
		undoHistoryRefused(t, ph, cn, 0, []string{sha}, "main/p.md")
	})
	t.Run("page log", func(t *testing.T) {
		*fault = nil
		cn := importOpContent(t)
		undoHistoryCommit(t, cn, "Create", map[string]string{"main/p.md": "# P\n"})
		sha := undoHistoryCommit(t, cn, "Save", map[string]string{"main/p.md": "# P\n\ntwo\n"})
		*fault = x4FailingOn("Log", "main/p.md")
		ph := sharedtest.HoldPages(t, cn)
		undoHistoryRefused(t, ph, cn, 0, []string{sha}, "main/p.md")
	})
	for name, rel := range map[string]string{"page text": "main/p.md", "upload": layouttest.Uploads(layouttest.Own("alice"), "x.bin")} {
		t.Run(name, func(t *testing.T) {
			*fault = nil
			cn := importOpContent(t)
			undoHistoryCommit(t, cn, "Create", map[string]string{rel: "one\r\n"})
			sha := undoHistoryCommit(t, cn, "Save", map[string]string{rel: "two\r\n"})
			*fault = x4FailingAtRel(rel)
			ph := sharedtest.HoldPages(t, cn)
			undoHistoryRefused(t, ph, cn, refusal.RefusedConflict, []string{sha}, rel)
		})
	}
	t.Run("task file", func(t *testing.T) {
		*fault = nil
		cn := importOpContent(t)
		ph := sharedtest.HoldPages(t, cn)
		first := newTestTask(t, ph, cn, "alice", "first", false)
		second := newTestTask(t, ph, cn, "alice", "second", false)
		sha, rel := storeHead(t, cn), x4TaskFileOf(t, cn, "second")
		*fault = x4FailingAtRel(rel)
		undoHistoryRefused(t, ph, cn, refusal.RefusedConflict, []string{sha}, rel)
		*fault = nil
		if open := openByID(cn, "alice"); open[first.ID] == nil || open[second.ID] == nil {
			t.Errorf("first open %v, second open %v", open[first.ID] != nil, open[second.ID] != nil)
		}
	})
}

// x4TaskFileOf: the task file the newest version changed that holds a
// task titled title.
func x4TaskFileOf(t *testing.T, cn *Content, title string) string {
	t.Helper()
	for _, rel := range storeHeadFiles(t, cn, "") {
		if text, _ := storeRead(cn, rel); strings.HasSuffix(rel, ".json") && strings.Contains(text, title) {
			return rel
		}
	}
	t.Fatalf("no task file of the newest version holds %q", title)
	return ""
}

// TestARenameCommitsOthersDraftsOnlyOfWhatItWrites's task files on
// SQLite: bob's rename re-points the link in alice's task in the main
// space's list, so her draft of that task file is landed first, in her
// name (by its writer: no private folder's owner says whose it is; the
// task store's catch-up does it as the rename plans its task files,
// before CommitOthersDrafts would), then
// the link re-pointed in bob's landing (the main space's list is his to
// write, as the page); carol's draft of her private task file, which the
// rename doesn't write, stays her draft.
func TestOnSQLiteARenameCommitsOthersTaskDraftsOnlyOfWhatItWrites(t *testing.T) {
	x4OnSQLite(t, "TestARenameCommitsOthersDraftsOnlyOfWhatItWrites")
	cn := movesWiki(t)
	cn.Cfg.Caps.History = true
	cn.PageStore()
	ph := sharedtest.HoldPages(t, cn)
	newTestTask(t, ph, cn, "alice", "See [[x]]", false)
	newTestTask(t, ph, cn, "carol", "Feed the hens", true)
	drafts := map[string]string{"See [[x]]": "alice", "Feed the hens": "carol"}
	files := map[string]string{}
	for _, f := range moveTaskFilesOf(t, cn, cn.TaskFiles.EveryOwner()) {
		rel := storeRel(cn, f.Path)
		for title, user := range drafts {
			if text := storePage(cn, rel); strings.Contains(text, title) {
				files[user] = rel
				writersLand(t, cn, user, rel, strings.Replace(text, title, title+" soon", 1), true)
			}
		}
	}
	if len(files) != 2 || files["alice"] == files["carol"] {
		t.Fatalf("not one task file of alice's and one of carol's: %v", files)
	}
	if _, _, err := cn.RenamePageOp(ph, access.AsUser("bob"), "main/x", "main/x2", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := storePage(cn, files["alice"]); !strings.Contains(got, "See [[x2]] soon") {
		t.Fatalf("her task file: %q; want her draft's text, its link re-pointed", got)
	}
	log, err := cn.GitLog(filepath.Join(cn.Cfg.Data, files["alice"]), 4)
	var authors []string
	for _, v := range log {
		authors = append(authors, v.Author)
	}
	if err != nil || !slices.Equal(authors, []string{"bob", "alice", "alice"}) {
		t.Errorf("her task file's versions by %q (%v); want bob's rename after her draft, landed as hers, after her task's creation", authors, err)
	}
	if len(log) > 1 && log[1].Msg != commitwords.TasksUncommittedSaved.Say() {
		t.Errorf("her draft's version: %q; want the task store's catch-up (%q)", log[1].Msg, commitwords.TasksUncommittedSaved.Say())
	}
	left, err := cn.UnversionedFiles(context.Background(), storage.UnversionedAsk{Rel: files["carol"]})
	if err != nil || len(left) != 1 {
		t.Errorf("carol's task draft: %v %v; want left unversioned", left, err)
	}
	if w, err := cn.Writer(files["carol"]); w != "carol" || err != nil {
		t.Errorf("carol's task draft's writer: %q %v", w, err)
	}
	if got := storePage(cn, files["carol"]); !strings.Contains(got, "Feed the hens soon") {
		t.Errorf("carol's task file: %q; want her draft's text", got)
	}
}
