//go:build sqlitestore

package wiki_test

import (
	"context"
	"zonewiki/internal/sqlitestore"
	"zonewiki/internal/storage"
)

// The wiki's tests on the SQLite store, in the build with the tag
// sqlitestore: its opener.
func init() {
	spaceMoveStartSQLiteOpen = func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
		return sqlitestore.Open(context.Background(), db, rules, sqlitestore.Options{NoSync: !sync})
	}
}
