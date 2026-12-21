package wiki

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// A wiki of space stores with one key (main alone) may have sequences
// left open as well (a later space's first write, a store made since): the
// start's finish looks at .zone/sequences there too, so one that can't be
// listed stops the start rather than reading as none.
func TestFinishSequencesOneKeySpaceStores(t *testing.T) {
	wk := testWiki(t, nil)
	if err := os.MkdirAll(filepath.Join(wk.Store.Cfg.Data, "main"), 0o777); err != nil {
		t.Fatal(err)
	}
	wk.Store.SplitStores(place.SpaceStores, []storage.StoreKey{"main"})
	top := wk.Store.StatePath("sequences")
	if err := os.MkdirAll(filepath.Dir(top), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(top, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	var err error
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { err = wk.finishSequences(ph) })
	if err == nil || !strings.Contains(err.Error(), "mend that and start again") {
		t.Errorf("one space store, sequences unlistable: %v, want the start stopped", err)
	}
}
