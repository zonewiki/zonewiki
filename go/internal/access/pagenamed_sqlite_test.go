//go:build sqlitestore

package access

// The access tests (PageNamed) on the SQLite store, in the build with the tag
// sqlitestore: its opener for pageNamedOnSQLite.

import (
	"context"
	"testing"
	"zonewiki/internal/sqlitestore"
	"zonewiki/internal/storage"
)

func init() { pageNamedSQLiteOpen = pageNamedSQLiteOpener }

// pageNamedSQLiteOpener: the SQLite store's opener for the test t, each
// store it opens closed when the test ends (after the wiki has settled:
// registered before it is made).
func pageNamedSQLiteOpener(t testing.TB) func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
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
