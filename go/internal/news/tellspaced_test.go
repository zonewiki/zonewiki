package news

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// Under SpaceStores a page of the main space is told to the spaces the
// teller is in by their stores' folders (dev, not spaces/dev): dev with
// bob, who is in it and reads the page (Tellables).
func TestTellablesSpacedNameEachSpaceByItsStore(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("the wiki kept in another store is never split")
	}
	wk := testNews(t, map[string]string{"main/plan": "# Plan\n", "dev/x": "# X\n"})
	keys := []storage.StoreKey{"main", "dev"}
	for _, k := range keys {
		if err := os.MkdirAll(filepath.Join(wk.Store.Cfg.Data, string(k)), 0o777); err != nil {
			t.Fatal(err)
		}
	}
	wk.Store.SplitStores(place.SpaceStores, keys)
	newsWithGroups(t, wk, nil, "alice:dev", "bob:dev", "carol")
	names, groups := wk.Tellables(access.AsUser("alice"), "main/plan")
	if !slices.Equal(names, []string{"bob", "carol"}) || len(groups) != 1 || groups[0].Name != "dev" || !slices.Equal(groups[0].Who, []string{"bob"}) {
		t.Errorf("names %v, groups %+v; want bob and carol, dev with bob", names, groups)
	}
}
