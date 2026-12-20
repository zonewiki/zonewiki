package content

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// undoWindowBusy: n empty commits on top of the store key's newest, each
// a second later than the one before and all after now (one git
// fast-import: a landing each would take minutes), as a busy space's.
func undoWindowBusy(t *testing.T, cn *Content, key storage.StoreKey, n int) {
	t.Helper()
	repo := filepath.Join(cn.Cfg.Data, string(key))
	branch, err := exec.Command("git", "-C", repo, "symbolic-ref", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	var stream strings.Builder
	start := time.Now().Unix() + 60
	for i := range n {
		msg := fmt.Sprintf("Busy %d\n", i)
		fmt.Fprintf(&stream, "commit %s\ncommitter Busy <busy@zone> %d +0000\ndata %d\n%s", strings.TrimSpace(string(branch)), start+int64(i), len(msg), msg)
		if i == 0 {
			fmt.Fprintf(&stream, "from %s\n", versionsPrintedHead(t, cn, key))
		}
		stream.WriteString("\n")
	}
	cmd := exec.Command("git", "-C", repo, "fast-import", "--quiet")
	cmd.Stdin = strings.NewReader(stream.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fast-import: %v: %s", err, out)
	}
}

// undoWindowOffers: the versions Changes offers user to undo of the
// newest n rows they see.
func undoWindowOffers(t *testing.T, cn *Content, user access.Asker, n int) map[storage.VersionAt]history.UndoOffer {
	t.Helper()
	listed, err := cn.WikiChanges(user, history.ChangesOf{}, n)
	if err != nil {
		t.Fatal(err)
	}
	return cn.UndoOffers(user, listed, history.ChangedTasks{})
}

// The undo window is each store's own: a space busy past
// history.UndoWindow pushes no change of a quiet one out of it, so the
// quiet one's Undo is still offered and done, and what bob, who sees main
// alone, is offered doesn't change with dev's activity (no side channel
// on a space he can't see). Dev's own old change is out of dev's window
// and refused as too old; a store whose log can't be read, or none of the
// wiki's, puts nothing in the window and takes nothing of another out.
func TestUndoWindowIsEachStoresOwn(t *testing.T) {
	cn, devEdit := versionsPrintedSplit(t)
	withGroups(t, cn, nil, "alice:dev,main", "bob:main")
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	r5SplitLand(t, cn, "bob", "main/a.md", "# A\n\nbob's\n")
	mainEdit := storage.VersionAt{Store: "main", ID: versionsPrintedHead(t, cn, "main")}
	before := undoWindowOffers(t, cn, bob, 10)
	if _, ok := before[mainEdit]; !ok {
		t.Fatalf("bob's offers before dev got busy: %v; want main's %v", before, mainEdit)
	}
	undoWindowBusy(t, cn, "dev", history.UndoWindow)
	if after := undoWindowOffers(t, cn, bob, 10); !maps.EqualFunc(after, before, func(a, b history.UndoOffer) bool { return fmt.Sprint(a) == fmt.Sprint(b) }) {
		t.Errorf("bob's offers changed with dev's activity: %v, before %v", after, before)
	}
	if offers := undoWindowOffers(t, cn, alice, history.UndoWindow+20); offers[mainEdit].Undo != mainEdit {
		t.Errorf("alice's offers after dev got busy: no undo of main's %v", mainEdit)
	}
	if err := cn.CheckUndo(bob, []storage.VersionAt{mainEdit}); err != nil {
		t.Errorf("bob's undo of main's %v after dev got busy: %v", mainEdit, err)
	}
	old := storage.VersionAt{Store: "dev", ID: devEdit}
	if err := cn.CheckUndo(alice, []storage.VersionAt{old}); err == nil || err.Error() != pages.MsgUndoTooOld.With(old.Short(), history.UndoWindow).String() {
		t.Errorf("alice's undo of dev's %v, out of dev's window: %v; want too old", old, err)
	}
	if err := os.RemoveAll(filepath.Join(cn.Cfg.Data, "dev", ".git", "objects")); err != nil {
		t.Fatal(err)
	}
	recent := cn.RecentCommits([]storage.StoreKey{"dev", "main", "ops", "main"})
	for v := range recent.Tasks {
		if v.Store != "main" {
			t.Errorf("the window holds %v of a store unread or none of the wiki's", v)
		}
	}
	if !recent.Has(mainEdit) {
		t.Errorf("main's %v left the window with dev's log unreadable", mainEdit)
	}
	if err := cn.CheckUndo(alice, []storage.VersionAt{{Store: "dev", ID: devEdit}}); err == nil {
		t.Error("alice's undo of dev's change with dev's log unreadable: not refused")
	} else if _, ok := refusal.RefusalOf(err); !ok {
		t.Errorf("alice's undo of dev's change with dev's log unreadable: %v; want a refusal", err)
	}
}
