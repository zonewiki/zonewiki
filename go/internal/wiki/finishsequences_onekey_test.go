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

// On space stores with one key (main alone), a sequence an earlier run
// left open is finished at the start: one stopped before anything landed
// (its folder without an intent) is taken away, as on two stores.
func TestFinishSequencesOneKeySpaceStoresFinishes(t *testing.T) {
	wk := testWiki(t, nil)
	if err := os.MkdirAll(filepath.Join(wk.Store.Cfg.Data, "main"), 0o777); err != nil {
		t.Fatal(err)
	}
	wk.Store.SplitStores(place.SpaceStores, []storage.StoreKey{"main"})
	open := filepath.Join(wk.Store.StatePath("sequences"), "1")
	if err := os.MkdirAll(open, 0o700); err != nil {
		t.Fatal(err)
	}
	var err error
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { err = wk.finishSequences(ph) })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(open); !os.IsNotExist(err) {
		t.Errorf("the open sequence %s: %v, want it finished and gone", open, err)
	}
}
