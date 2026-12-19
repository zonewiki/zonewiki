package shared

import (
	"fmt"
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
		moves[from] = fmt.Sprintf("spaces/dev/big/p%03d", i)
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
