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

// .zone/sequences that can't be listed (a file there, as root too): on
// two stores the start's finish answers an error, which stops the start
// (MakeReady: Fatal); on one store it looks at nothing and answers none.
func TestFinishSequencesListingFailedStopsTheStart(t *testing.T) {
	for _, split := range []bool{false, true} {
		wk := newIn(t, nil, split) // one store: a wiki kept whole
		if split {
			for _, k := range []string{"main", "dev"} {
				if err := os.MkdirAll(filepath.Join(wk.Store.Cfg.Data, k), 0o777); err != nil {
					t.Fatal(err)
				}
			}
			wk.Store.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev"})
		}
		top := wk.Store.StatePath("sequences")
		if err := os.MkdirAll(filepath.Dir(top), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(top, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		var err error
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { err = wk.finishSequences(ph) })
		if split != (err != nil) || split && !strings.Contains(err.Error(), "mend that and start again") {
			t.Errorf("on two stores %v: %v", split, err)
		}
	}
}
