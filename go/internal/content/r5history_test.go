package content

import (
	"context"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// r5History: the history of the main space's store on a wiki kept in a
// repository per space (place.SpaceStores), of the store "" on one kept
// whole; a test of another store's asks HistoryIn itself. storeHead,
// storeHeadFiles and storeBack read it.
func (cn *Content) r5History() storage.History {
	key := storage.StoreKey("")
	if cn.Layout() == place.SpaceStores {
		key = place.MainSpaceName
	}
	h, err := cn.HistoryIn(key)
	if err != nil {
		panic(err)
	}
	return h
}

// r5ChangesOf: the history's Changes of the versions ids (of
// r5History's store), by id, moves found or not, as store's CommitsChanges and
// CommitsRenames read them before R5; fails the test where the history
// couldn't say.
func (cn *Content) r5ChangesOf(t *testing.T, ids []string, moves bool) map[string]storage.Change {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), history.GitTimeout)
	defer cancel()
	vs := make([]storage.Version, 0, len(ids))
	for _, id := range ids {
		vs = append(vs, storage.Version(id))
	}
	out := map[string]storage.Change{}
	if err := cn.r5History().Changes(ctx, vs, storage.ChangesAsk{Moves: moves}, func(c storage.Change) bool {
		out[string(c.ID)] = c
		return true
	}); err != nil {
		t.Fatal(err)
	}
	return out
}
