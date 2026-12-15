package content

// The SQLite store's cases of tests git's store has through a mode, a
// broken .git or a failing git (OnDiskOnly there): the same reads failing
// through the store double of storesuite_x4_test.go, each answered as on
// git, never as "nothing there". Not parallel: x4OnSQLite sets OpenStore.

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"

	"zonewiki/internal/commitwords"
)

// TestAnUnfollowedIdIsKeptWhileItsTaskCantBeRead on SQLite: bob's task
// file a row the store can't read.
func TestOnSQLiteAnUnfollowedIdIsKeptWhileItsTaskCantBeRead(t *testing.T) {
	fault, _ := x4OnSQLite(t, "TestAnUnfollowedIdIsKeptWhileItsTaskCantBeRead")
	cn := membersWiki(t)
	teamList(t, cn, "alice")
	bob := cn.TaskFiles.OpenPath(taskmodel.UserOwner("bob"))
	storeTasksByHand(t, cn, bob, &access.Task{ID: strictFindID, Title: "Bob's", CreatedAt: "2026-01-01T00:00:00Z"})
	cn.ChangeWatches("alice", func(w *shared.Watched) bool {
		w.Unfollowed = append(w.Unfollowed, strictFindID)
		return true
	})
	*fault = x4Unreadable(storeRel(cn, bob))
	if _, err := cn.FollowListOp(access.AsUser("alice"), "team", true); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(cn.WatchesOf("alice").Unfollowed, strictFindID) {
		t.Error("an unfollowed id dropped while its task can't be read")
	}
}

// TestTasksMtimesNeverRepeatsOverAFolderItCantRead on SQLite: alice's
// task folder's rows can't be read.
func TestOnSQLiteTasksMtimesNeverRepeatsOverAFolderItCantRead(t *testing.T) {
	fault, _ := x4OnSQLite(t, "TestTasksMtimesNeverRepeatsOverAFolderItCantRead")
	cn := testContent(t, nil)
	withUsers(t, cn, "alice")
	newTestTask(t, cn, "alice", "Own", true)
	if a, b := cn.TasksMtimes(), cn.TasksMtimes(); a != b {
		t.Fatalf("two keys over one state: %q, %q", a, b)
	}
	*fault = x4Unreadable(storeRel(cn, cn.TaskFiles.Dir(taskmodel.UserOwner("alice"))))
	if a, b := cn.TasksMtimes(), cn.TasksMtimes(); a == b {
		t.Errorf("one key twice while alice's folder can't be read: %q", a)
	}
}

// TestTaskRecordsKeepAnUnlistedListsSavedArchive on SQLite: the list's
// folder's rows can't be listed.
func TestOnSQLiteTaskRecordsKeepAnUnlistedListsSavedArchive(t *testing.T) {
	fault, _ := x4OnSQLite(t, "TestTaskRecordsKeepAnUnlistedListsSavedArchive")
	cn := testContent(t, map[string]string{"notes/a": "# A\n"})
	withUsers(t, cn, "alice")
	mustList(t, cn, "alice", "work", false)
	newTestTask(t, cn, "alice", "Report", false, "list", "work")
	archive := cn.TaskFiles.PathIn("", "work", "closed-2025-01.json")
	storeTasksByHand(t, cn, archive, &access.Task{ID: "a1", Title: "Archived", List: "work", CreatedAt: "2025-01-01T10:00:00", ClosedAt: "2025-01-10T10:00:00"})
	if got := taskStampsTitles(cn); !strings.Contains(got, "Archived") {
		t.Fatalf("to start with: %q", got)
	}
	saved := x4ReadDisk(t, cn.ArchiveDocsPath(archive))
	*fault = func(op, arg string) error {
		if op == "Files.Entries" {
			return x4Unreadable(storeRel(cn, filepath.Dir(archive)))(op, arg)
		}
		return nil
	}
	if got := taskStampsTitles(cn); strings.Contains(got, "Archived") {
		t.Errorf("the unlisted list's archive is read: %q", got)
	}
	*fault = nil
	if got := x4ReadDisk(t, cn.ArchiveDocsPath(archive)); got != saved {
		t.Error("the saved records changed while the list couldn't be listed")
	}
	if got := taskStampsTitles(cn); !strings.Contains(got, "Archived") {
		t.Errorf("once listed again: %q", got)
	}
}

// TestARestoredTaskIsSkippedWhileTheSpacesCantBeListed on SQLite: the
// users' folders' rows can't be read (a store without folders has no
// file in a folder's place).
func TestOnSQLiteARestoredTaskIsSkippedWhileTheSpacesCantBeListed(t *testing.T) {
	fault, _ := x4OnSQLite(t, "TestARestoredTaskIsSkippedWhileTheSpacesCantBeListed")
	cn := b3cTaskFilesWiki(t)
	if cn.TaskFolderElsewhere("t-alice", taskmodel.SpaceOwner("dev")) == false {
		t.Fatal("to start with: a task restored into dev takes up alice's files")
	}
	*fault = x4Unreadable("spaces/~")
	if cn.TaskFolderElsewhere("t-alice", taskmodel.SharedOwner) == false {
		t.Error("a task restored into the main space under t-alice takes up alice's files while spaces/~/ can't be listed")
	}
}

// TestAnIdIsTakenWhileATaskFilesFolderCantBeLookedInto on SQLite: the
// main space's task files' rows can't be read.
func TestOnSQLiteAnIdIsTakenWhileATaskFilesFolderCantBeLookedInto(t *testing.T) {
	fault, _ := x4OnSQLite(t, "TestAnIdIsTakenWhileATaskFilesFolderCantBeLookedInto")
	cn := b3cTaskFilesWiki(t)
	alice := access.AsUser("alice")
	if !cn.ClaimUnsaved(alice, "0a1b2c3d-0000-4000-8000-00000000aaaa") {
		t.Fatal("alice doesn't claim a new id")
	}
	*fault = x4Unreadable("_tasks/files")
	if cn.ClaimUnsaved(alice, "0a1b2c3d-0000-4000-8000-00000000bbbb") {
		t.Error("a dialog's upload claims an id while _tasks/files can't be looked into")
	}
	data := jsonobj.Obj{}
	data.Set("title", "Water the plants")
	data.Set("list", ownList(t, cn, "alice"))
	data.Set("id", "0a1b2c3d-0000-4000-8000-00000000cccc")
	if _, err := cn.CreateTask(alice, data, commitwords.TaskCreated.Say()); err == nil {
		t.Error("a task is created under an id while _tasks/files can't be looked into")
	}
}

// TestUploadLandingRefusesWhatItCantLookAt on SQLite: the upload's rows
// can't be read; refused as a write that can't be made now, nothing
// written.
func TestOnSQLiteUploadLandingRefusesWhatItCantLookAt(t *testing.T) {
	fault, _ := x4OnSQLite(t, "TestUploadLandingRefusesWhatItCantLookAt")
	cn := importOpContent(t)
	alice, main := access.AsUser("alice"), cn.PlaceOf("index")
	putFile(t, cn, "_assets/a.png", []byte("kept"))
	*fault = x4Unreadable("_assets")
	want := pages.MsgUploadUnwritable.With("a.png").String()
	if _, there, err := cn.SeeUpload(main, "a.png"); err == nil || err.Error() != want {
		t.Errorf("the question saw there=%v and %v, want %q", there, err, want)
	}
	if err := cn.StoreUpload(alice, main, "a.png", strings.NewReader("mine"), "", shared.UploadSeen{}); err == nil || err.Error() != want {
		t.Errorf("an upload over a file it can't look at: %v, want %q", err, want)
	}
	if name, err := cn.StoreFreeUpload(alice, main, "a.png", strings.NewReader("mine"), ""); err == nil || err.Error() != want {
		t.Errorf("a free name beside a file it can't look at: %q %v, want %q", name, err, want)
	}
	if _, err := cn.FreeUploadName(main, "a.png"); err == nil {
		t.Error("a name the store can't look at was free")
	}
	*fault = nil
	if names := moveAssetNames(t, cn); len(names) != 1 || uploadLandingFile(t, cn, "_assets/a.png") != "kept" {
		t.Errorf("the folder holds %q", names)
	}
}

// TestAnUndoOfPagesLeavesNoneWhereOneCantBeWritten on SQLite: the undo's
// landing fails; none of the pages is written back, and the error is the
// landing's, not "written anyway".
func TestOnSQLiteAnUndoOfPagesLeavesNoneWhereItsLandingFails(t *testing.T) {
	fault, _ := x4OnSQLite(t, "TestAnUndoOfPagesLeavesNoneWhereOneCantBeWritten")
	cn, sha := undoLandPages(t)
	*fault = x4Failing("Land")
	if _, err := cn.UndoChangesOp(access.AsUser("alice"), []string{sha}, "", nil); err == nil || pagefiles.WrittenAnyway(err) {
		t.Errorf("%v: want the landing's error, nothing written", err)
	}
	*fault = nil
	undoLandHolds(t, cn, "# N\n\nChanged.\n", "a/one.md", "b/two.md", "c/three.md")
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
	first := newTestTask(t, cn, "alice", "first", false)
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
	if _, err := cn.UndoChangesOp(alice, []string{head}, "", nil); err == nil || pagefiles.WrittenAnyway(err) {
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
	for _, rel := range []string{"p.md", "q.md"} {
		writersLand(t, cn, "alice", rel, "# "+rel+"\n", false)
	}
	writersLand(t, cn, "alice", "p.md", "# p.md\nchanged\n", true)
	writersLand(t, cn, "bob", "q.md", "# q.md\nchanged\n", true)
	return cn
}

// TestUnversionedFailedIsNeverAllCommitted and
// TestUncommittedEntriesSayAGitFailure on SQLite: the store's Unversioned
// fails.
func TestOnSQLiteUnversionedFailedIsNeverAllCommitted(t *testing.T) {
	fault, _ := x4OnSQLite(t, "TestUnversionedFailedIsNeverAllCommitted")
	at := func(cn *Content, rel string) string { return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)) }
	alice := access.AsUser("alice")
	for name, read := range map[string]func(cn *Content) (said string, err error){
		"CommitOthersDraft": func(cn *Content) (string, error) { return "", cn.CommitOthersDraft(alice, "q", at(cn, "q.md")) },
		"CommitOthersDrafts": func(cn *Content) (string, error) {
			cn.ForgetDrafts("q.md")
			return "", cn.CommitOthersDrafts(alice, nil)
		},
		"KeepPending": func(cn *Content) (string, error) { _, err := cn.KeepPending(at(cn, "p.md"), "p"); return "", err },
		"KeepPendingPages": func(cn *Content) (string, error) {
			_, err := cn.KeepPendingPages([]string{at(cn, "p.md")}, "p")
			return "", err
		},
		"UncommittedEntries": func(cn *Content) (string, error) { _, err := cn.UncommittedEntries(); return "", err },
		"undo's file": func(cn *Content) (string, error) {
			_, err := pages.Uncommitted(nil).Has(cn.Pages, "p.md", at(cn, "p.md"))
			return "", err
		},
		"CommitDrafts": func(cn *Content) (string, error) {
			var err error
			said := stderrOf(t, func() { err = cn.CommitDrafts() })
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
			if said, err := read(cn); err == nil {
				t.Errorf("the history failed, and %s went on as if nothing were uncommitted (said %q)", name, said)
			}
			*fault = nil
			if storeHead(t, cn) != head {
				t.Errorf("%s made a version while the history failed", name)
			}
		})
	}
}

// TestUncommittedDiffOfAPage's and TestPageChangeOfAPage's failing cases
// on SQLite: the store's Diff, Unversioned or Log fails; an error, or ok
// false, never "no change".
func TestOnSQLiteUncommittedDiffAndPageChangeFailClosed(t *testing.T) {
	fault, _ := x4OnSQLite(t, "TestUncommittedDiffOfAPage and TestPageChangeOfAPage")
	cn := importOpContent(t)
	cn.PageStore()
	writersLand(t, cn, "alice", "a.md", "# A\n", false)
	writersLand(t, cn, "alice", "b.md", "# B\n", false)
	writersLand(t, cn, "alice", "a.md", "# A\nmore\n", true)
	a, b, ctx := filepath.Join(cn.Cfg.Data, "a.md"), filepath.Join(cn.Cfg.Data, "b.md"), t.Context()
	if d, err := cn.UncommittedDiff(ctx, a); err != nil || !strings.Contains(d, "+more") {
		t.Fatalf("the draft's diff: %q %v", d, err)
	}
	if dirty, _, ok := cn.PageChange("a.md", a); !dirty || !ok {
		t.Fatalf("the draft: %v %v", dirty, ok)
	}
	if dirty, at, ok := cn.PageChange("b.md", b); dirty || at.IsZero() || !ok {
		t.Fatalf("b as landed: %v %v %v", dirty, at, ok)
	}
	*fault = x4Failing("Diff")
	if d, err := cn.UncommittedDiff(ctx, a); err == nil {
		t.Errorf("the store's diff failed: %q, no error", d)
	}
	for _, op := range []string{"Unversioned", "Log"} {
		*fault = x4Failing(op)
		if _, _, ok := cn.PageChange("b.md", b); ok {
			t.Errorf("%s failing: ok", op)
		}
	}
}

// TestAVersionThatCantBeReadIsAnError on SQLite: the store can't read the
// version's text, then can't read the history at all.
func TestOnSQLiteAVersionThatCantBeReadIsAnError(t *testing.T) {
	fault, _ := x4OnSQLite(t, "TestAVersionThatCantBeReadIsAnError")
	cn := importOpContent(t)
	first := versionsTestWrite(t, cn, "a.md", "# A\none\n", "Create a")
	second := versionsTestWrite(t, cn, "a.md", "# A\ntwo\n", "Update a")
	gone := storeLand(t, cn, "", "Delete a", map[string]*string{"a.md": nil})
	entries := []history.GitEntry{{Sha: second, Path: "a.md"}, {Sha: first, Path: "a.md"}}
	withGone := append([]history.GitEntry{{Sha: gone, Path: "a.md"}}, entries...)
	now := filepath.Join(cn.Cfg.Data, "a.md")
	if text, deleted, ok, err := cn.VersionText(t.Context(), now, withGone, gone); err != nil || !ok || !deleted || text != "# A\ntwo\n" {
		t.Fatalf("the deletion, all read: %q deleted %v ok %v %v", text, deleted, ok, err)
	}
	*fault = x4FailingOn("At", second+":a.md")
	if text, deleted, ok, err := cn.VersionText(t.Context(), now, entries, second); err == nil {
		t.Errorf("a version that can't be read read: %q deleted %v ok %v", text, deleted, ok)
	}
	if text, deleted, ok, err := cn.VersionText(t.Context(), now, withGone, gone); err == nil {
		t.Errorf("the deletion of a version that can't be read read: %q deleted %v ok %v", text, deleted, ok)
	}
	if text, _, ok, err := cn.VersionText(t.Context(), now, entries, first); err != nil || !ok || text != "# A\none\n" {
		t.Errorf("the version before: %q %v %v", text, ok, err)
	}
	*fault = x4Failing("At", "Log", "Change", "Changes", "Head")
	if text, deleted, ok, err := cn.VersionText(t.Context(), now, entries, first); err == nil {
		t.Errorf("the history failing: %q deleted %v ok %v", text, deleted, ok)
	}
}

// TestAVersionsParentThatCantBeReadIsAnError on SQLite: the deleting
// version's change can't be read; a restore while the history can't be
// read is an error, never a refusal.
func TestOnSQLiteAVersionsParentThatCantBeReadIsAnError(t *testing.T) {
	fault, _ := x4OnSQLite(t, "TestAVersionsParentThatCantBeReadIsAnError")
	cn := importOpContent(t)
	versionsTestWrite(t, cn, "a.md", "# A\none\n", "Create a")
	gone := storeLand(t, cn, "", "Delete a", map[string]*string{"a.md": nil})
	now := filepath.Join(cn.Cfg.Data, "a.md")
	entries := must(cn.GitLog(now, 0))
	if text, deleted, ok, err := cn.VersionText(t.Context(), now, entries, gone); err != nil || !ok || !deleted || text != "# A\none\n" {
		t.Fatalf("the deletion: %q deleted %v ok %v %v", text, deleted, ok, err)
	}
	*fault = x4Failing("Change", "Changes")
	if text, deleted, ok, err := cn.VersionText(t.Context(), now, entries, gone); err == nil {
		t.Errorf("the change failing, read: %q deleted %v ok %v", text, deleted, ok)
	}
	*fault = nil
	versionsTestWrite(t, cn, "b.md", "# B\none\n", "Create b")
	b := versionsTestWrite(t, cn, "b.md", "# B\ntwo\n", "Update b")
	*fault = x4Failing("At", "Log", "Change", "Changes", "Head")
	if _, _, err := cn.RestorePageOp(access.AsUser("alice"), "b", b, ""); err == nil {
		t.Error("the history failing: restored")
	} else if _, refused := refusal.RefusalOf(err); refused {
		t.Errorf("the history failing: refused, %v", err)
	}
	*fault = nil
	if got := pageWritesText(t, cn, "b"); got != "# B\ntwo\n" {
		t.Errorf("b holds %q", got)
	}
}

// TestTextBeforeTellsNoneFromCouldntRead on SQLite: the store can't read
// the text.
func TestOnSQLiteTextBeforeTellsNoneFromCouldntRead(t *testing.T) {
	fault, _ := x4OnSQLite(t, "TestTextBeforeTellsNoneFromCouldntRead")
	cn := importOpContent(t)
	first := versionsTestWrite(t, cn, "a.md", "# A\none\n", "Create a")
	if text, err := cn.TextBefore(first, "b.md"); text != "" || err != nil {
		t.Errorf("b, not in it: %q %v", text, err)
	}
	*fault = x4FailingOn("At", first+":a.md")
	if text, err := cn.TextBefore(first, "a.md"); err == nil {
		t.Errorf("a text that can't be read read as %q", text)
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
		undoHistoryRefused(t, cn, 0, []string{sha}, rels...)
	})
	t.Run("batch log", func(t *testing.T) {
		*fault = nil
		cn, sha, _ := undoHistoryMany(t)
		*fault = x4Failing("Log", "Changes")
		if since, set, err := cn.UndoLookups([]string{sha}, pages.UndoBatch+1); err == nil {
			t.Errorf("no error: %v %v", since, set)
		}
	})
	t.Run("latest log", func(t *testing.T) {
		*fault = nil
		cn := importOpContent(t)
		undoHistoryCommit(t, cn, "Create", map[string]string{"p.md": "# P\n"})
		sha := undoHistoryCommit(t, cn, "Save", map[string]string{"p.md": "# P\n\ntwo\n"})
		*fault = x4FailingOn("Log", "")
		undoHistoryRefused(t, cn, 0, []string{sha}, "p.md")
	})
	t.Run("page log", func(t *testing.T) {
		*fault = nil
		cn := importOpContent(t)
		undoHistoryCommit(t, cn, "Create", map[string]string{"p.md": "# P\n"})
		sha := undoHistoryCommit(t, cn, "Save", map[string]string{"p.md": "# P\n\ntwo\n"})
		*fault = x4FailingOn("Log", "p.md")
		undoHistoryRefused(t, cn, 0, []string{sha}, "p.md")
	})
	for name, rel := range map[string]string{"page text": "p.md", "upload": "spaces/~/alice/_assets/x.bin"} {
		t.Run(name, func(t *testing.T) {
			*fault = nil
			cn := importOpContent(t)
			undoHistoryCommit(t, cn, "Create", map[string]string{rel: "one\r\n"})
			sha := undoHistoryCommit(t, cn, "Save", map[string]string{rel: "two\r\n"})
			*fault = x4FailingAtRel(rel)
			undoHistoryRefused(t, cn, refusal.RefusedConflict, []string{sha}, rel)
		})
	}
	t.Run("task file", func(t *testing.T) {
		*fault = nil
		cn := importOpContent(t)
		first := newTestTask(t, cn, "alice", "first", false)
		second := newTestTask(t, cn, "alice", "second", false)
		sha, rel := storeHead(t, cn), x4TaskFileOf(t, cn, "second")
		*fault = x4FailingAtRel(rel)
		undoHistoryRefused(t, cn, refusal.RefusedConflict, []string{sha}, rel)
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

// TestUndoHistoryTaskReadsFailClosed on SQLite: the store's log and the
// task file's text failing.
func TestOnSQLiteUndoHistoryTaskReadsFailClosed(t *testing.T) {
	fault, _ := x4OnSQLite(t, "TestUndoHistoryTaskReadsFailClosed")
	cn := importOpContent(t)
	newTestTask(t, cn, "alice", "first", false)
	sha, rel := storeHead(t, cn), x4TaskFileOf(t, cn, "first")
	if at, err := cn.UndoOrder(); err != nil || at[sha] != 0 {
		t.Fatalf("%v %v", at, err)
	}
	if text, ok := cn.TaskFileAtHead(rel); !ok || !strings.Contains(text, "first") {
		t.Fatalf("%q: %q %v", rel, text, ok)
	}
	if text, ok := cn.TaskFileAtHead("_tasks/none.json"); !ok || text != "" {
		t.Errorf("a file new since: %q %v", text, ok)
	}
	*fault = x4Failing("Log", "Changes")
	if at, err := cn.UndoOrder(); err == nil {
		t.Errorf("the log failing, no error: %v", at)
	}
	*fault = x4FailingAtRel(rel)
	if text, ok := cn.TaskFileAtHead(rel); ok {
		t.Errorf("the text failing, read: %q", text)
	}
}

// TestARestoredDeletedPageLeavesAPageMadeMeanwhile on SQLite: bob makes
// notes as the restore's landing is under the commit lock (StepCommit);
// it isn't written over, the restore refused as the page existing.
func TestOnSQLiteARestoredDeletedPageLeavesAPageMadeMeanwhile(t *testing.T) {
	_, inner := x4OnSQLite(t, "TestARestoredDeletedPageLeavesAPageMadeMeanwhile")
	cn, _ := meanwhileContent(t)
	alice := access.AsUser("alice")
	if _, err := cn.DeletePageOp(alice, "notes", ""); err != nil {
		t.Fatal(err)
	}
	gone := storeHead(t, cn)
	made := false
	cn.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepCommit && !made && slices.ContainsFunc(l.Writes, func(w storage.Write) bool { return w.Rel == "notes.md" }) {
			made = true
			return x4LandHand(inner(), "notes.md", meanwhileHand)
		}
		return nil
	}
	_, err := cn.RestoreDeletedOp(alice, "notes", gone, "")
	cn.Steps = nil
	if !made {
		t.Fatal("the restore never landed")
	}
	if !meanwhileRefusedAs(err, refusal.RefusedExists) || pageWritesText(t, cn, "notes") != meanwhileHand {
		t.Errorf("%v, %q: want refused as existing, the page made meanwhile kept", err, pageWritesText(t, cn, "notes"))
	}
}

// TestARestoredDeletedPageLeavesAPageMadeAfterItsLook on SQLite: bob
// makes notes while the restore reads the deleted text.
func TestOnSQLiteARestoredDeletedPageLeavesAPageMadeAfterItsLook(t *testing.T) {
	fault, inner := x4OnSQLite(t, "TestARestoredDeletedPageLeavesAPageMadeAfterItsLook")
	cn, _ := meanwhileContent(t)
	alice := access.AsUser("alice")
	if _, err := cn.DeletePageOp(alice, "notes", ""); err != nil {
		t.Fatal(err)
	}
	gone := storeHead(t, cn)
	made := false
	*fault = func(op, arg string) error {
		if op == "At" && strings.HasSuffix(arg, ":notes.md") && !made {
			made = true
			return x4LandHand(inner(), "notes.md", meanwhileHand)
		}
		return nil
	}
	_, err := cn.RestoreDeletedOp(alice, "notes", gone, "")
	*fault = nil
	if !made {
		t.Fatal("the deleted text never read")
	}
	if !meanwhileRefusedAs(err, refusal.RefusedExists) || pageWritesText(t, cn, "notes") != meanwhileHand {
		t.Errorf("%v, %q: want refused as existing, the page made after the look kept", err, pageWritesText(t, cn, "notes"))
	}
}

// x4LandHand: text landed at rel on the store s itself, as bob, beside
// the wiki's own landings (no Steps, no lock).
func x4LandHand(s storage.Store, rel, text string) error {
	_, err := s.Land(context.Background(), storage.Landing{User: "bob", Message: "Create " + rel, Writes: []storage.Write{{Rel: rel, Text: &text}}})
	return err
}

// TestAMoveCommitsOthersWorkOnlyWhereItWrites on SQLite: bob's draft in
// cellar, which alice's rename doesn't write, stays a draft.
func TestOnSQLiteAMoveCommitsOthersWorkOnlyWhereItWrites(t *testing.T) {
	x4OnSQLite(t, "TestAMoveCommitsOthersWorkOnlyWhereItWrites")
	cn := moveGitOpsContent(t)
	cn.PageStore()
	writeSpace(t, cn, "shed", "members = alice:owns, bob\n")
	writeSpace(t, cn, "cellar", "members = bob:owns, frank\n")
	writersLand(t, cn, "bob", "spaces/cellar/draft.md", "# P\n", true)
	alice := access.AsUser("alice")
	if _, _, err := cn.RenamePageOp(alice, "spaces/garden/beds", "spaces/shed/beds", "", yesTo(cn, alice, "spaces/garden/beds", "spaces/shed/beds")); err != nil {
		t.Fatal(err)
	}
	if got := x4Uncommitted(t, cn); !slices.Equal(got, []string{"spaces/cellar/draft.md"}) {
		t.Errorf("left as drafts: %q; want cellar's", got)
	}
	if w, err := cn.Writer("spaces/cellar/draft.md"); w != "bob" || err != nil {
		t.Errorf("the draft's writer: %q %v", w, err)
	}
}

// TestARenameCommitsOthersDraftsOnlyOfWhatItWrites's pages on SQLite:
// bob's rename re-points the link on alice's page, so her draft of it is
// landed first, in her name, then the link re-pointed in Zonewiki's
// landing; her other draft and carol's in dev stay drafts. (Its task
// file half: TestOnSQLiteARenameCommitsOthersTaskDraftsOnlyOfWhatItWrites.)
func TestOnSQLiteARenameCommitsOthersDraftsOnlyOfWhatItWrites(t *testing.T) {
	x4OnSQLite(t, "TestARenameCommitsOthersDraftsOnlyOfWhatItWrites")
	cn := movesWiki(t)
	cn.Cfg.Caps.History = true
	cn.PageStore()
	files := placeLinks(t, cn, "x", "~alice")
	movesPage(t, cn, "spaces/~/alice/other.md")
	movesPage(t, cn, "spaces/dev/loose.md")
	writersLand(t, cn, "alice", "spaces/~/alice/links.md", "See [[x]].\n\nHers.\n", true)
	writersLand(t, cn, "alice", "spaces/~/alice/other.md", "# P\n\nHers.\n", true)
	writersLand(t, cn, "carol", "spaces/dev/loose.md", "# P\n\nCarol's.\n", true)
	if _, _, err := cn.RenamePageOp(access.AsUser("bob"), "x", "x2", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := storeFile(t, cn, files["~alice"]); got != "See [[x2]].\n\nHers.\n" {
		t.Fatalf("her page: %q", got)
	}
	log, err := cn.GitLog(files["~alice"], 3)
	if err != nil || len(log) < 2 {
		t.Fatalf("her page's versions: %v %v", log, err)
	}
	if !strings.Contains(log[0].Msg, "Re-point") || log[0].Author == "bob" || log[1].Author != "alice" {
		t.Errorf("her page's versions: %q by %q, %q by %q; want Zonewiki's re-pointing after her draft, landed as hers",
			log[0].Msg, log[0].Author, log[1].Msg, log[1].Author)
	}
	if got := x4Uncommitted(t, cn); !slices.Equal(got, []string{"spaces/dev/loose.md", "spaces/~/alice/other.md"}) {
		t.Errorf("left as drafts: %q; want her other draft and carol's alone", got)
	}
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
	newTestTask(t, cn, "alice", "See [[x]]", false)
	newTestTask(t, cn, "carol", "Feed the hens", true)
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
	if _, _, err := cn.RenamePageOp(access.AsUser("bob"), "x", "x2", "", ""); err != nil {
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

// x4Uncommitted: the files not yet in a version, A-Z.
func x4Uncommitted(t *testing.T, cn *Content) []string {
	t.Helper()
	var out []string
	for _, f := range must(cn.UncommittedFiles()) {
		out = append(out, f.Filepath)
	}
	slices.Sort(out)
	return out
}
