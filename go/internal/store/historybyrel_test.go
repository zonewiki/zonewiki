package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// The wiki kept in two stores has no history of the whole: WholeHistory
// fails every read, saying so, while each store's history answers
// (HistoryOf); SplitStores opens the pages again on the stores it names.
func TestWholeHistoryFailsOnSeveralStores(t *testing.T) {
	st, _, _ := perRepoStore(t, true)
	rules := storage.NameRules{Page: func(string) bool { return true }}
	st.SplitStores(place.OneStore, nil)
	if keys := st.OpenPages(rules).Keys(); !slices.Equal(keys, []storage.StoreKey{""}) {
		t.Fatalf("one store: %q", keys)
	}
	st.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev"})
	p := st.OpenPages(rules)
	if keys := p.Keys(); !slices.Equal(keys, []storage.StoreKey{"main", "dev"}) {
		t.Fatalf("SplitStores: the pages kept on %q", keys)
	}
	ctx := context.Background()
	if v, err := WholeHistory(p).Head(ctx); err == nil || !strings.Contains(err.Error(), "several stores") {
		t.Errorf("WholeHistory's Head: %q, %v; want refused", v, err)
	}
	if WholeHistory(p).VersionForm("abcdef0") {
		t.Error("WholeHistory's VersionForm: a version taken")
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
