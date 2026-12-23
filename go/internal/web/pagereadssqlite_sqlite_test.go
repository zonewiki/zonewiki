//go:build sqlitestore

package web

// The web's page reads on the SQLite store, in the build with the tag
// sqlitestore: pageReadsSQLiteUse.

import (
	"context"
	"testing"
	"zonewiki/internal/sqlitestore"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// pageReadsSQLiteKept: the test's wikis kept in the SQLite store
// (storetest.OpenerInUse(), with a history), put back when the test ends.
func pageReadsSQLiteKept(t *testing.T) {
	before := storetest.OpenerInUse()
	storetest.UseStore(&store.Opener{Caps: storage.Caps{History: true}, Open: pageReadsSQLiteOpener(t)})
	t.Cleanup(func() { storetest.UseStore(before) })
}

func init() { pageReadsSQLiteUse = pageReadsSQLiteKept }

// pageReadsSQLiteOpener: the SQLite store's opener for the test t, each
// store it opens closed when the test ends (after the wiki has settled:
// registered before it is made).
func pageReadsSQLiteOpener(t testing.TB) func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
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
