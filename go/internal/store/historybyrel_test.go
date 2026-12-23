package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// The wiki kept in two stores has no history of the whole: each store's
// history answers (HistoryOf), their log is merged (LogAll, each version
// with its store), and the store's own history() refuses;
// SplitStores opens the pages again on the stores it names.
func TestEachStoreHasItsHistoryOnSeveralStores(t *testing.T) {
	st, _, _ := perRepoStore(t, true)
	rules := storage.NameRules{Page: func(string) bool { return true }}
	st.SplitStores(place.SpaceStores, []storage.StoreKey{""})
	if keys := st.OpenPages(rules).Keys(); !slices.Equal(keys, []storage.StoreKey{""}) {
		t.Fatalf("one store: %q", keys)
	}
	st.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev"})
	p := st.OpenPages(rules)
	if keys := p.Keys(); !slices.Equal(keys, []storage.StoreKey{"main", "dev"}) {
		t.Fatalf("SplitStores: the pages kept on %q", keys)
	}
	ctx := context.Background()
	stores := map[storage.StoreKey]bool{}
	if err := p.LogAll(ctx, storage.LogAll{In: storage.Whole()}, func(v storage.VersionAt, c storage.Change) bool {
		stores[v.Store] = v.ID == c.ID
		return true
	}); err != nil || !stores["main"] || !stores["dev"] || len(stores) != 2 {
		t.Errorf("LogAll over main and dev: %v, %v; want versions of both, each with its store", stores, err)
	}
	for _, key := range []storage.StoreKey{"main", "dev"} {
		h, err := p.HistoryOf(key)
		if err != nil {
			t.Fatal(err)
		}
		if v, err := h.Head(ctx); err != nil || v == "" {
			t.Errorf("the head of %q: %q, %v", key, v, err)
		}
	}
	if _, ok := st.keptHistory(); ok {
		t.Error("keptHistory: the history of one store kept for a wiki in two")
	}
	if h, _, cancel, err := st.history(); !errors.Is(err, errSeveralStores) {
		cancel()
		t.Errorf("history of a wiki in two stores: %v, %v; want refused, not the folder above them", h, err)
	}
}

// r5WholeHistory: the history of the store "" p is kept whole in.
func r5WholeHistory(p Pages) storage.History {
	h, err := p.HistoryOf("")
	if err != nil {
		panic(err)
	}
	return h
}
