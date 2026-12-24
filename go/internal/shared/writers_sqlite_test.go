//go:build sqlitestore

package shared

// The shared tests on the SQLite store, in the build with the tag
// sqlitestore: its opener, writersSQLiteOpen (foldersOnStores' sqlite
// case, storetest.WrapStores).

import (
	"context"
	"sync"
	"testing"
	"zonewiki/internal/sqlitestore"
	"zonewiki/internal/storage"
)

func init() { writersSQLiteOpen = writersSQLiteOpener }

// writersSQLiteOpener: the SQLite store's opener for the test t, each
// store it opens closed when the test ends (after the wiki has settled:
// registered before it is made), the one close of a store the wiki left
// open. Stores may be opened side by side.
func writersSQLiteOpener(t testing.TB) func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
	var mu sync.Mutex
	var opened []*sqlitestore.Store
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		for _, s := range opened {
			s.Close()
		}
	})
	return func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
		s, err := sqlitestore.Open(context.Background(), db, rules, sqlitestore.Options{NoSync: !sync})
		if err == nil {
			mu.Lock()
			defer mu.Unlock()
			opened = append(opened, s)
		}
		return s, err
	}
}
