package shared

import (
	"errors"
	"os"
	"slices"
	"testing"
	"zonewiki/internal/access"
)

// The folder of the watch files that can't be listed as they are loaded (a
// file in its place) is no folder without watches: a move of a page says
// that it couldn't take them along, and once the folder is back they are
// there without a restart, and move.
func TestWatchesOfAnUnlistedFolderComeBack(t *testing.T) {
	sh := testShared(t, map[string]string{"main/a": "# A\n"})
	if !sh.ChangeWatches("alice", func(w *Watched) bool { w.Watch["main/a"] = 1; return true }) {
		t.Fatal("not written")
	}
	dir, aside := sh.WatchDir(), sh.WatchDir()+"-aside"
	if err := errors.Join(os.Rename(dir, aside), os.WriteFile(dir, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	sh.WatchStore.By = nil // as at a start
	moved := func() bool {
		return sh.WatchesMoved(access.AsUser("bob"), map[string]string{"main/a": "main/b"}, "", "", false)
	}
	if moved() {
		t.Error("a move took everyone's watches along, with the folder unread")
	}
	if names, listed := sh.movingWatchers(); listed || slices.Contains(names, "") {
		t.Errorf("the folder counts as listed, or as a user without a name: %q", names)
	}
	if err := errors.Join(os.Remove(dir), os.Rename(aside, dir)); err != nil {
		t.Fatal(err)
	}
	if w := sh.WatchesOf("alice"); w.Watch["main/a"] != 1 {
		t.Errorf("the folder is back, and alice watches %v", w.Watch)
	}
	if !moved() {
		t.Error("a move with the folder back didn't take the watches along")
	}
}
