package content

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/pages"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// versionsPrintedSplit: content on two roots, the stores main and dev
// (Data/main, Data/dev under place.SpaceStores, each its own repository
// holding its first commit), dev/b then edited by alice; dev's newest
// version, that edit. Skipped without git, or on another store.
func versionsPrintedSplit(t *testing.T) (cn *Content, head storage.Version) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || store.OpenerInUse() != nil {
		t.Skip("no git, or the wiki kept in another store")
	}
	cn = testContent(t, map[string]string{"main/a": "# A\n", "dev/b": "# B\n"})
	cn.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev"})
	cn.Cfg.Caps.History = true
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
	if keys := cn.HistoryKeys(); len(keys) != 2 { // the pages opened: a landing asks them
		t.Fatalf("HistoryKeys: %q", keys)
	}
	text := "# B\n\nmore\n"
	if _, err := cn.LandWrites(context.Background(), store.Landing{User: "alice", Message: "Edit b",
		Writes: []storage.Write{{Rel: "dev/b.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	return cn, versionsPrintedHead(t, cn, "dev")
}

// versionsPrintedHead: the newest version of the store key.
func versionsPrintedHead(t *testing.T, cn *Content, key storage.StoreKey) storage.Version {
	t.Helper()
	h, err := cn.HistoryIn(key)
	if err != nil {
		t.Fatal(err)
	}
	v, err := h.Head(context.Background())
	if err != nil || v == "" {
		t.Fatalf("the head of %q: %q, %v", key, v, err)
	}
	return v
}

// On two roots a change of dev's is named with its store wherever a
// list door shows it to one who sees dev: the refusal a person reads
// (its short form), and the address that names it again (Changes'
// undo_refused), which reads back to the same change in the same store.
// One who doesn't see dev is answered as for no change, and nothing
// printed names dev's change by its short form. A page's log carries
// the page's store in each entry, and each opens through the page door
// by its bare hash.
func TestVersionsPrintedOnTwoRootsCarryTheStore(t *testing.T) {
	cn, head := versionsPrintedSplit(t)
	withGroups(t, cn, nil, "alice:dev,main", "bob:main")
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	ph := sharedtest.HoldPages(t, cn)
	short := storage.ShortVersion(head) + "@dev"
	asked := []string{string(head) + "@dev"}
	vs, err := cn.UndoVersions(asked)
	if err != nil || len(vs) != 1 || vs[0] != (storage.VersionAt{Store: "dev", ID: head}) {
		t.Fatalf("UndoVersions(%q): %v, %v", asked, vs, err)
	}
	// Undone, the latest changes being each store's (R5); undone again it
	// is refused.
	if _, err := cn.UndoChangesOp(ph, alice, vs, "", nil); err != nil {
		t.Fatalf("alice's undo of dev's change: %v", err)
	}
	if _, err := cn.UndoChangesOp(ph, alice, vs, "", nil); err == nil {
		t.Error("alice's second undo of dev's change: undone again")
	}
	named := pages.UndoRefusedNames(asked)
	if want := string(head[:12]) + "@dev"; len(named) != 1 || named[0] != want {
		t.Fatalf("undo_refused of %q: %q; want %q", asked, named, want)
	}
	back, err := cn.UndoVersions(named)
	if err != nil || len(back) != 1 {
		t.Fatalf("UndoVersions(%q): %v, %v", named, back, err)
	}
	if full, _, ok := cn.CommitOf(back[0]); !ok || full != vs[0] {
		t.Errorf("undo_refused %q reads back as %v, %v; want %v", named, full, ok, vs[0])
	}
	log, err := cn.PageLog(alice, false, filepath.Join(cn.Cfg.Data, "dev", "b.md"))
	if err != nil || len(log) != 3 {
		t.Fatalf("dev/b's log: %+v, %v", log, err)
	}
	for _, e := range log {
		if e.Sha.Store != "dev" {
			t.Errorf("dev/b's version %s in store %q", e.Sha.ID, e.Sha.Store)
		}
		if id, ok := cn.PageVersion("dev/b", string(e.Sha.ID)); !ok || history.VersionIndex(log, id) < 0 {
			t.Errorf("dev/b's version %s doesn't open by its bare hash: %q, %v", e.Sha.ID, id, ok)
		}
	}
	// A refusal a person reads names dev's change with its store: a
	// move in dev isn't undone.
	if _, err := cn.LandWrites(context.Background(), store.Landing{User: "alice", Message: "Rename b",
		Writes: []storage.Write{{Rel: "dev/c.md", From: "dev/b.md"}}}); err != nil {
		t.Fatal(err)
	}
	moved := storage.VersionAt{Store: "dev", ID: versionsPrintedHead(t, cn, "dev")}
	if _, err := cn.UndoChangesOp(ph, alice, []storage.VersionAt{moved}, "", nil); err == nil || err.Error() != pages.MsgUndoMovedPage.With(moved.Short()).String() {
		t.Errorf("alice's undo of dev's move: %v; want it named %s", err, moved.Short())
	} else if !strings.HasSuffix(moved.Short(), "@dev") {
		t.Errorf("dev's move printed %q, without its store", moved.Short())
	}
	// Bob is answered for dev's changes word for word as for one dev
	// never had (his own words echoed): nothing learned of them.
	for _, v := range []storage.VersionAt{moved, vs[0]} {
		madeUp := storage.VersionAt{Store: "dev", ID: storage.Version(strings.Repeat("e", len(v.ID)))}
		_, none := cn.UndoChangesOp(ph, bob, []storage.VersionAt{madeUp}, "", nil)
		_, err := cn.UndoChangesOp(ph, bob, []storage.VersionAt{v}, "", nil)
		if none == nil || err == nil || err.Error() != strings.ReplaceAll(none.Error(), madeUp.String(), v.String()) {
			t.Errorf("bob's undo of dev's %s, which he doesn't see: %v; for no change: %v", v.Short(), err, none)
		} else if strings.Contains(err.Error(), short) || strings.Contains(err.Error(), moved.Short()) {
			t.Errorf("bob's undo of dev's %s names a change by its short form: %v", v.Short(), err)
		} else if rf, ok := refusal.RefusalOf(err); !ok || rf.Kind != refusal.RefusedNotFound {
			t.Errorf("bob's undo of dev's %s: %v; want as no change", v.Short(), err)
		}
	}
}

// An undo's commit message names what it undid by its hash alone, cut as
// a person is shown it (storage.ShortVersion): an undo lands in the
// store of what it undoes, and a commit names no store.
func TestVersionsPrintedUndoMessageHoldsTheHashAlone(t *testing.T) {
	storeOnDiskOnly(t, "git commit ids")
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	pastContentCommitPage(t, cn, "p.md", "# P\n\nfirst\n", "Create p")
	edit := pastContentCommitPage(t, cn, "p.md", "# P\n\nsecond\n", "Save p")
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.UndoChangesOp(ph, alice, undoVersionsAt(t, edit), "", nil); err != nil {
		t.Fatal(err)
	}
	if subject := moveGitIn(t, cn, "log", "-1", "--format=%s"); subject != commitwords.ChangeUndone.Say(edit[:7], "Save p") {
		t.Errorf("the undo's subject: %q", subject)
	}
}

// An undo that names alice's change in dev and her change in main, each
// hers to undo, is refused at the door Changes' undo calls, and again
// where Changes says why (CheckUndo), as reaching two spaces: a
// conflict, in the words pagefiles gives it, still ErrAcrossStores, and
// nothing undone in either store.
func TestVersionsPrintedUndoAcrossTwoSpacesIsRefused(t *testing.T) {
	cn, devHead := versionsPrintedSplit(t)
	withGroups(t, cn, nil, "alice:dev,main")
	text := "# A\n\nmore\n"
	if _, err := cn.LandWrites(context.Background(), store.Landing{User: "alice", Message: "Edit a",
		Writes: []storage.Write{{Rel: "main/a.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	mainHead := versionsPrintedHead(t, cn, "main")
	vs, err := cn.UndoVersions([]string{string(devHead) + "@dev", string(mainHead) + "@main"})
	if err != nil || len(vs) != 2 {
		t.Fatalf("UndoVersions: %v, %v", vs, err)
	}
	alice := access.AsUser("alice")
	_, undoErr := cn.UndoChangesOp(sharedtest.HoldPages(t, cn), alice, vs, "", nil)
	for name, err := range map[string]error{"UndoChangesOp": undoErr, "CheckUndo": cn.CheckUndo(alice, vs)} {
		rf, refused := refusal.RefusalOf(err)
		if !refused || rf.Kind != refusal.RefusedConflict || !errors.Is(err, storage.ErrAcrossStores) ||
			rf.Text() != "This change reaches two spaces, which are kept apart: nothing was written." {
			t.Errorf("%s of a change in dev and one in main: %v; want the conflict of two spaces", name, err)
		}
	}
	for key, head := range map[storage.StoreKey]storage.Version{"dev": devHead, "main": mainHead} {
		if now := versionsPrintedHead(t, cn, key); now != head {
			t.Errorf("%s's head moved from %s to %s: undone", key, head, now)
		}
	}
}
