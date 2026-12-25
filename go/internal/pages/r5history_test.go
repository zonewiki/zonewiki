package pages

import (
	"context"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// r5ChangesOf: the history's Changes of the versions ids (of
// accesstest.MainHistory's store), by id, moves found or not, as store's
// CommitsChanges and CommitsRenames read them before R5; fails the test
// where the history couldn't say.
func (cn *Pages) r5ChangesOf(t *testing.T, ids []string, moves bool) map[string]storage.Change {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), history.GitTimeout)
	defer cancel()
	vs := make([]storage.Version, 0, len(ids))
	for _, id := range ids {
		vs = append(vs, storage.Version(id))
	}
	out := map[string]storage.Change{}
	if err := accesstest.MainHistory(t, cn.Access).Changes(ctx, vs, storage.ChangesAsk{Moves: moves}, func(c storage.Change) bool {
		out[string(c.ID)] = c
		return true
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// r5RenamedTo: the file version v moved to make rel ("": none) and the
// lines the move added and deleted, as the history's Log of rel up to v
// gives them (store's RenamedTo before R5); an error where it couldn't
// say.
func (cn *Pages) r5RenamedTo(t *testing.T, v, rel string) (added, deleted int, old string, err error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), history.GitTimeout)
	defer cancel()
	var c storage.Change
	err = accesstest.MainHistory(t, cn.Access).Log(ctx, storage.LogAsk{Rel: rel, Upto: storage.Version(v), Max: 1, Files: true, Moves: true, Lines: true}, func(got storage.Change) bool {
		c = got
		return false
	})
	if err != nil || string(c.ID) != v {
		return 0, 0, "", err
	}
	for _, f := range c.Files {
		if f.Rel == rel && f.How == storage.Moved {
			return max(f.Added, 0), max(f.Deleted, 0), f.From, nil
		}
	}
	return 0, 0, "", nil
}
