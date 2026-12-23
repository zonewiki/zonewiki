//go:build sqlitestore

package mcp

// The tools' page reads on the SQLite store, in the build with the tag
// sqlitestore: mcpSQLiteUse.

import (
	"context"
	"testing"
	"zonewiki/internal/sqlitestore"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// mcpSQLiteKept: the test's wikis kept in the SQLite store
// (storetest.OpenerInUse(), with a history), put back when the test ends.
func mcpSQLiteKept(t *testing.T) {
	before := storetest.OpenerInUse()
	storetest.UseStore(&store.Opener{Caps: storage.Caps{History: true}, Open: mcpSQLiteOpener(t)})
	t.Cleanup(func() { storetest.UseStore(before) })
}

func init() { mcpSQLiteUse = mcpSQLiteKept }

// mcpSQLiteOpener: the SQLite store's opener for the test t, each
// store it opens closed when the test ends (after the wiki has settled:
// registered before it is made).
func mcpSQLiteOpener(t testing.TB) func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
	var opened []*sqlitestore.Store
	t.Cleanup(func() {
		for _, s := range opened {
			s.Close()
		}
	})
	return func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
		s, err := sqlitestore.Open(context.Background(), db, rules, sqlitestore.Options{NoSync: !sync})
		if err == nil {
			opened = append(opened, s)
		}
		return s, err
	}
}
