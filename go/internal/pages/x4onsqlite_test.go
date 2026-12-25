package pages

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// TestUploadLandingRefusesWhatItCantLookAt on SQLite: the upload's rows
// can't be read; refused as a write that can't be made now, nothing
// written.
func TestOnSQLiteUploadLandingRefusesWhatItCantLookAt(t *testing.T) {
	fault, _ := x4OnSQLite(t, "TestUploadLandingRefusesWhatItCantLookAt")
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice, main := access.AsUser("alice"), cn.PlaceOf("main/index")
	accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Main, "a.png"), []byte("kept"))
	*fault = storetest.FailUnreadable(layouttest.Uploads(layouttest.Main))
	want := msgUploadUnwritable.With("a.png").String()
	if _, there, err := cn.SeeUpload(main, "a.png"); err == nil || err.Error() != want {
		t.Errorf("the question saw there=%v and %v, want %q", there, err, want)
	}
	if err := cn.StoreUpload(ph, alice, main, "a.png", strings.NewReader("mine"), "", shared.UploadSeen{}); err == nil || err.Error() != want {
		t.Errorf("an upload over a file it can't look at: %v, want %q", err, want)
	}
	if name, err := cn.StoreFreeUpload(ph, alice, main, "a.png", strings.NewReader("mine"), ""); err == nil || err.Error() != want {
		t.Errorf("a free name beside a file it can't look at: %q %v, want %q", name, err, want)
	}
	if _, err := cn.freeUploadName(main, "a.png"); err == nil {
		t.Error("a name the store can't look at was free")
	}
	*fault = nil
	if names := moveAssetNames(t, cn); len(names) != 1 || uploadLandingFile(t, cn, layouttest.Uploads(layouttest.Main, "a.png")) != "kept" {
		t.Errorf("the folder holds %q", names)
	}
}

// TestAVersionThatCantBeReadIsAnError on SQLite: the store can't read the
// version's text, then can't read the history at all.
func TestOnSQLiteAVersionThatCantBeReadIsAnError(t *testing.T) {
	fault, _ := x4OnSQLite(t, "TestAVersionThatCantBeReadIsAnError")
	cn := importOpContent(t)
	first := versionsTestWrite(t, cn, "main/a.md", "# A\none\n", "Create a")
	second := versionsTestWrite(t, cn, "main/a.md", "# A\ntwo\n", "Update a")
	gone := accesstest.Land(t, cn.Access, "", "Delete a", map[string]*string{"main/a.md": nil})
	entries := []history.GitEntry{{Sha: storage.VersionAt{ID: storage.Version(second)}, Path: "main/a.md"}, {Sha: storage.VersionAt{ID: storage.Version(first)}, Path: "main/a.md"}}
	withGone := append([]history.GitEntry{{Sha: storage.VersionAt{ID: storage.Version(gone)}, Path: "main/a.md"}}, entries...)
	now := filepath.Join(cn.Cfg.Data, "main/a.md")
	if text, deleted, ok, err := cn.VersionText(t.Context(), now, withGone, gone); err != nil || !ok || !deleted || text != "# A\ntwo\n" {
		t.Fatalf("the deletion, all read: %q deleted %v ok %v %v", text, deleted, ok, err)
	}
	*fault = x4FailingOn("At", second+":main/a.md")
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
	ph := sharedtest.HoldPages(t, cn)
	versionsTestWrite(t, cn, "main/a.md", "# A\none\n", "Create a")
	gone := accesstest.Land(t, cn.Access, "", "Delete a", map[string]*string{"main/a.md": nil})
	now := filepath.Join(cn.Cfg.Data, "main/a.md")
	entries := must(cn.GitLog(now, 0))
	if text, deleted, ok, err := cn.VersionText(t.Context(), now, entries, gone); err != nil || !ok || !deleted || text != "# A\none\n" {
		t.Fatalf("the deletion: %q deleted %v ok %v %v", text, deleted, ok, err)
	}
	*fault = x4Failing("Change", "Changes")
	if text, deleted, ok, err := cn.VersionText(t.Context(), now, entries, gone); err == nil {
		t.Errorf("the change failing, read: %q deleted %v ok %v", text, deleted, ok)
	}
	*fault = nil
	versionsTestWrite(t, cn, "main/b.md", "# B\none\n", "Create b")
	b := versionsTestWrite(t, cn, "main/b.md", "# B\ntwo\n", "Update b")
	*fault = x4Failing("At", "Log", "Change", "Changes", "Head")
	if _, _, err := cn.RestorePageOp(ph, access.AsUser("alice"), "main/b", b, ""); err == nil {
		t.Error("the history failing: restored")
	} else if _, refused := refusal.RefusalOf(err); refused {
		t.Errorf("the history failing: refused, %v", err)
	}
	*fault = nil
	if got := accesstest.PageIfThere(t, cn.Access, "main/b"); got != "# B\ntwo\n" {
		t.Errorf("b holds %q", got)
	}
}

// TestTextBeforeTellsNoneFromCouldntRead on SQLite: the store can't read
// the text.
func TestOnSQLiteTextBeforeTellsNoneFromCouldntRead(t *testing.T) {
	fault, _ := x4OnSQLite(t, "TestTextBeforeTellsNoneFromCouldntRead")
	cn := importOpContent(t)
	first := versionsTestWrite(t, cn, "main/a.md", "# A\none\n", "Create a")
	if text, err := cn.TextBefore(first, "main/b.md"); text != "" || err != nil {
		t.Errorf("b, not in it: %q %v", text, err)
	}
	*fault = x4FailingOn("At", first+":main/a.md")
	if text, err := cn.TextBefore(first, "main/a.md"); err == nil {
		t.Errorf("a text that can't be read read as %q", text)
	}
}

// TestARestoredDeletedPageLeavesAPageMadeMeanwhile on SQLite: bob makes
// notes as the restore's landing is under the commit lock (StepCommit);
// it isn't written over, the restore refused as the page existing.
func TestOnSQLiteARestoredDeletedPageLeavesAPageMadeMeanwhile(t *testing.T) {
	_, inner := x4OnSQLite(t, "TestARestoredDeletedPageLeavesAPageMadeMeanwhile")
	cn, _ := meanwhileContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	if _, err := cn.DeletePageOp(ph, alice, "main/notes", ""); err != nil {
		t.Fatal(err)
	}
	gone := accesstest.Head(t, cn.Access)
	made := false
	cn.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepCommit && !made && slices.ContainsFunc(l.Writes, func(w storage.Write) bool { return w.Rel == "main/notes.md" }) {
			made = true
			return x4LandHand(inner(), "main/notes.md", meanwhileHand)
		}
		return nil
	}
	_, err := cn.RestoreDeletedOp(ph, alice, "main/notes", gone, "")
	cn.Steps = nil
	if !made {
		t.Fatal("the restore never landed")
	}
	if !meanwhileRefusedAs(err, refusal.RefusedExists) || accesstest.PageIfThere(t, cn.Access, "main/notes") != meanwhileHand {
		t.Errorf("%v, %q: want refused as existing, the page made meanwhile kept", err, accesstest.PageIfThere(t, cn.Access, "main/notes"))
	}
}

// TestARestoredDeletedPageLeavesAPageMadeAfterItsLook on SQLite: bob
// makes notes while the restore reads the deleted text.
func TestOnSQLiteARestoredDeletedPageLeavesAPageMadeAfterItsLook(t *testing.T) {
	fault, inner := x4OnSQLite(t, "TestARestoredDeletedPageLeavesAPageMadeAfterItsLook")
	cn, _ := meanwhileContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	if _, err := cn.DeletePageOp(ph, alice, "main/notes", ""); err != nil {
		t.Fatal(err)
	}
	gone := accesstest.Head(t, cn.Access)
	made := false
	*fault = func(op, arg string) error {
		if op == "At" && strings.HasSuffix(arg, ":main/notes.md") && !made {
			made = true
			return x4LandHand(inner(), "main/notes.md", meanwhileHand)
		}
		return nil
	}
	_, err := cn.RestoreDeletedOp(ph, alice, "main/notes", gone, "")
	*fault = nil
	if !made {
		t.Fatal("the deleted text never read")
	}
	if !meanwhileRefusedAs(err, refusal.RefusedExists) || accesstest.PageIfThere(t, cn.Access, "main/notes") != meanwhileHand {
		t.Errorf("%v, %q: want refused as existing, the page made after the look kept", err, accesstest.PageIfThere(t, cn.Access, "main/notes"))
	}
}

// TestAMoveCommitsOthersWorkOnlyWhereItWrites on SQLite: bob's draft in
// cellar, which alice's rename doesn't write, stays a draft.
func TestOnSQLiteAMoveCommitsOthersWorkOnlyWhereItWrites(t *testing.T) {
	x4OnSQLite(t, "TestAMoveCommitsOthersWorkOnlyWhereItWrites")
	cn := moveGitOpsContent(t)
	ph := sharedtest.HoldPages(t, cn)
	cn.PageStore()
	accesstest.WriteSpace(t, cn.Access, "shed", "members = alice:owns, bob\n")
	accesstest.WriteSpace(t, cn.Access, "cellar", "members = bob:owns, frank\n")
	accesstest.LandEdit(t, cn.Access, "bob", layouttest.Space("cellar", "draft.md"), "# P\n", true)
	alice := access.AsUser("alice")
	if _, _, err := cn.RenamePageOp(ph, alice, layouttest.Space("garden", "beds"), layouttest.Space("shed", "beds"), "", yesTo(cn, alice, layouttest.Space("garden", "beds"), layouttest.Space("shed", "beds"))); err != nil {
		t.Fatal(err)
	}
	if got := x4Uncommitted(t, cn); !slices.Equal(got, []string{layouttest.Space("cellar", "draft.md")}) {
		t.Errorf("left as drafts: %q; want cellar's", got)
	}
	if w, err := cn.Writer(layouttest.Space("cellar", "draft.md")); w != "bob" || err != nil {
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
	ph := sharedtest.HoldPages(t, cn)
	cn.Cfg.Caps.History = true
	cn.PageStore()
	files := placeLinks(t, cn, "/main/x", "~alice")
	movesPage(t, cn, layouttest.Own("alice", "other.md"))
	movesPage(t, cn, layouttest.Space("dev", "loose.md"))
	accesstest.LandEdit(t, cn.Access, "alice", layouttest.Own("alice", "links.md"), "See [[/main/x]].\n\nHers.\n", true)
	accesstest.LandEdit(t, cn.Access, "alice", layouttest.Own("alice", "other.md"), "# P\n\nHers.\n", true)
	accesstest.LandEdit(t, cn.Access, "carol", layouttest.Space("dev", "loose.md"), "# P\n\nCarol's.\n", true)
	if _, _, err := cn.RenamePageOp(ph, access.AsUser("bob"), "main/x", "main/x2", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := accesstest.File(t, cn.Access, files["~alice"]); got != "See [[/main/x2]].\n\nHers.\n" {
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
	if got := x4Uncommitted(t, cn); !slices.Equal(got, []string{layouttest.Space("dev", "loose.md"), layouttest.Own("alice", "other.md")}) {
		t.Errorf("left as drafts: %q; want her other draft and carol's alone", got)
	}
}
