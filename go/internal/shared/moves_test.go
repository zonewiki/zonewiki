package shared

import (
	"fmt"
	"maps"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
)

// A folder's move asks a disabled watcher as if signed in once, not once
// for each key that moved: the settings are copied once for carol, and her
// watches all follow.
func TestAWatchMoveForADisabledWatcherCopiesTheSettingsOnce(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	moves := map[string]string{}
	watch := map[string]int64{}
	for i := range 200 {
		from := fmt.Sprintf("big/p%03d", i)
		moves[from] = fmt.Sprintf("dev/big/p%03d", i)
		watch[from] = 1
	}
	cn.ChangeWatches("carol", func(w *Watched) bool { w.Watch = watch; return true })
	cn.Settings().Users["carol"].Disabled = true
	before := cn.SignedInCopies.Load()
	cn.WatchesMoved(access.AsUser("alice"), moves, "big", layouttest.Space("dev", "big"), false)
	if n := cn.SignedInCopies.Load() - before; n != 1 {
		t.Errorf("the settings copied %d times for one disabled watcher", n)
	}
	w := cn.WatchesOf("carol").Watch
	if _, ok := w[layouttest.Space("dev", "big/p000")]; !ok || len(w) != 200 {
		t.Errorf("carol's watches didn't follow: %d", len(w))
	}
}

// Of a folder's move in place only in part, the watch of a page that stayed
// (moved to itself) stays, and of each folder that holds it; the others follow.
func TestAWatchMoveInPartKeepsWhatStayed(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	cn.ChangeWatches("alice", func(w *Watched) bool {
		w.Watch = map[string]int64{"main/big/": 1, "main/big/a": 1, "main/big/f/": 1, "main/big/f/b": 1, "main/big/g/": 1, "main/big/g/c": 1}
		return true
	})
	cn.WatchesMoved(access.AsUser("alice"), map[string]string{"main/big/a": "main/moved/a", "main/big/f/b": "main/big/f/b", "main/big/g/c": "main/moved/g/c"}, "main/big", "main/moved", false)
	got, want := slices.Sorted(maps.Keys(cn.WatchesOf("alice").Watch)), []string{"main/big/", "main/big/f/", "main/big/f/b", "main/moved/a", "main/moved/g/", "main/moved/g/c"}
	if !slices.Equal(got, want) {
		t.Errorf("alice watches %q, want %q", got, want)
	}
}
