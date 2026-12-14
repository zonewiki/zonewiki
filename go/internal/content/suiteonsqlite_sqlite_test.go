//go:build sqlitestore

package content

import (
	"context"
	"zonewiki/internal/sqlitestore"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// Under the tag sqlitestore every wiki of content's tests is kept in a
// SQLite store (store.OpenStore): its pages landed in the database
// wiki.db in its folder (store.NewIn), which the wiki opens as the
// tagged build does (go/sqlitestore.go); the tests that look at a disk
// skipped (wikitest.OnDiskOnly).
func init() {
	store.OpenStore = &store.Opener{Caps: storage.Caps{History: true},
		Open: func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
			return sqlitestore.Open(context.Background(), db, rules, sqlitestore.Options{NoSync: !sync})
		}}
}
