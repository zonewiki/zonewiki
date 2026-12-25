package content

import (
	"context"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// r5History: the history of the main space's store on a wiki kept in a
// repository per space (a store per space), of the store "" on one kept
// whole; a test of another store's asks HistoryIn itself. accesstest.MainHistory,
// which accesstest.Head and the like read, is the same one.
func (cn *Content) r5History() storage.History {
	key := storage.StoreKey("")
	if slices.Contains(cn.HistoryKeys(), place.MainSpaceName) { // "" where one store keeps the wiki whole (SQLite)
		key = place.MainSpaceName
	}
	h, err := cn.HistoryIn(key)
	if err != nil {
		panic(err)
	}
	return h
}

// r5StoreOf: the store the wiki rel is kept in under the wiki's layout
// (its key) and the rel inside it, as git in that store's repository
// names it; the test fails where the rel is in no store.
func r5StoreOf(t testing.TB, cn *Content, rel string) (key, inner string) {
	t.Helper()
	key, inner, ok := place.StoreOf(rel)
	if !ok {
		t.Fatalf("%q is in no store of the wiki's", rel)
	}
	return key, inner
}

// r5ChangesOf: the history's Changes of the versions ids of
// the store key, by id, moves found or not, as store's CommitsChanges and
// CommitsRenames read them before R5; fails the test where the history
// couldn't say.
func (cn *Content) r5ChangesOf(t *testing.T, key storage.StoreKey, ids []string, moves bool) map[string]storage.Change {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), history.GitTimeout)
	defer cancel()
	vs := make([]storage.Version, 0, len(ids))
	for _, id := range ids {
		vs = append(vs, storage.Version(id))
	}
	out := map[string]storage.Change{}
	h, err := cn.HistoryIn(key)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Changes(ctx, vs, storage.ChangesAsk{Moves: moves}, func(c storage.Change) bool {
		out[string(c.ID)] = c
		return true
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// r5Git: git run as Zonewiki runs it in the main space's repository
// (storetest.GitIn), which r5History reads.
func r5Git(t testing.TB, cn *Content, args ...string) store.GitResult {
	t.Helper()
	return storetest.GitIn(t, cn.Store, place.MainSpaceName, args...)
}

// r5GitOut: r5Git's output, trimmed; fails the test where git fails.
func r5GitOut(t testing.TB, cn *Content, args ...string) string {
	t.Helper()
	r := r5Git(t, cn, args...)
	if r.Code != 0 {
		t.Fatalf("git %v: exit %d: %s", args, r.Code, r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}
