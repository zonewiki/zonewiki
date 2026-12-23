// A test's wiki on the stores of a store per space (OnStores), for
// the tests of every package, doors too.

package wikitest

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
)

// OnStores: wk kept from now on in the stores keys where each space is a store
// (store.Store's SplitStores: "main", "dev",
// "~/alice/home", "~/alice/journal"), each store's folder made in the
// wiki's folder where it isn't there; skipped where the wiki is kept in
// another store, which is never split. Called before the test's first
// read of the wiki's guide, which keeps its reading a second.
func OnStores(t testing.TB, wk *wiki.Wiki, keys ...string) {
	t.Helper()
	if storetest.KeptWhole() {
		t.Skip("the wiki kept in another store is never split")
	}
	stores := make([]storage.StoreKey, len(keys))
	for i, k := range keys {
		if err := os.MkdirAll(filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(k)), 0o777); err != nil {
			t.Fatal(err)
		}
		stores[i] = storage.StoreKey(k)
	}
	wk.Store.SplitStores(stores)
}
