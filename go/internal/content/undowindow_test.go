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
	"zonewiki/internal/access/accesstest"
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
	accesstest.Groups(t, cn.Access, nil, "alice:dev,main", "bob:main")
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
	if err := cn.CheckUndo(alice, []storage.VersionAt{old}); err == nil || err.Error() != pages.MsgUndoTooOld.With(old.Short(), "its space's", history.UndoWindow).String() {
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

// Whether a run's files were changed again since is asked of its own
// store's window alone: a later commit of the same rel in another store
// (a wiki split after it had a history) takes no offer away.
func TestUndoWindowChangedAgainIsAskedOfTheRunsStore(t *testing.T) {
	cn := testContent(t, nil)
	ours, other := storage.VersionAt{Store: "dev", ID: "d1"}, storage.VersionAt{Store: "main", ID: "m1"}
	run := []history.LogEntry{{Sha: ours, Files: []string{"x.md"}}}
	latest := history.RecentCommits{Files: map[string][]storage.VersionAt{"x.md": {other, ours}}, Tasks: map[storage.VersionAt]history.TaskMark{ours: {}, other: {}}}
	if !cn.UndoneTogether(run, latest) {
		t.Error("dev's run counted as changed again by main's commit of the same rel")
	}
	latest.Files["x.md"] = []storage.VersionAt{{Store: "dev", ID: "d2"}, ours}
	if cn.UndoneTogether(run, latest) {
		t.Error("dev's run not changed again, though dev changed its file since")
	}
}

// undoWindowLogFails: git's log of the store key's repository fails (a
// git on PATH failing --date-order there), every other git as it is. It
// changes PATH: no t.Parallel().
func undoWindowLogFails(t *testing.T, cn *Content, key string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	dir := filepath.Join(cn.Cfg.Data, key)
	script := "#!/bin/sh\nhere=0\ncase \"$PWD\" in '" + dir + "'*) here=1;; esac\n" +
		"for a in \"$@\"; do case \"$a\" in '" + dir + "'*) here=1;; esac; done\n" +
		"case \"$GIT_DIR\" in '" + dir + "'*) here=1;; esac\n" +
		"if [ $here = 1 ]; then for a in \"$@\"; do [ \"$a\" = --date-order ] && { echo 'fatal: failing on purpose' >&2; exit 1; }; done; fi\n" +
		"exec " + real + " \"$@\"\n"
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// A change whose store can't give its log, though the change itself is
// read, is refused as too old (its store's window is none), in its
// space's words; another store's change is undone as before.
func TestUndoWindowOfAnUnreadableLogRefusesAsTooOld(t *testing.T) {
	cn, devEdit := versionsPrintedSplit(t)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,main")
	alice := access.AsUser("alice")
	r5SplitLand(t, cn, "alice", "main/a.md", "# A\n\nalice's\n")
	mainEdit := storage.VersionAt{Store: "main", ID: versionsPrintedHead(t, cn, "main")}
	undoWindowLogFails(t, cn, "dev")
	dev := storage.VersionAt{Store: "dev", ID: devEdit}
	if _, _, ok := cn.CommitOf(dev); !ok {
		t.Fatalf("dev's %v can't be read with dev's log failing", dev)
	}
	if err := cn.CheckUndo(alice, []storage.VersionAt{dev}); err == nil || err.Error() != pages.MsgUndoTooOld.With(dev.Short(), "its space's", history.UndoWindow).String() {
		t.Errorf("alice's undo of dev's %v, dev's log failing: %v; want too old", dev, err)
	}
	if err := cn.CheckUndo(alice, []storage.VersionAt{mainEdit}); err != nil {
		t.Errorf("alice's undo of main's %v, dev's log failing: %v", mainEdit, err)
	}
}
