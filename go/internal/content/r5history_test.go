package content

import (
	"context"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// r5History: the history of the store "" the test's wiki is kept whole
// in; a test on a wiki kept in several stores asks HistoryIn itself.
func (cn *Content) r5History() storage.History {
	h, err := cn.HistoryIn("")
	if err != nil {
		panic(err)
	}
	return h
}

// r5ChangesOf: the history's Changes of the versions ids (of the store
// ""), by id, moves found or not, as store's CommitsChanges and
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
