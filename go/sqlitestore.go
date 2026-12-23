// The SQLite store in the build with the tag sqlitestore (go build -tags
// sqlitestore), never in Zonewiki's own build: this file and
// internal/sqlitestore alone name the store and its driver
// (scripts/released-modules.sh checks the build). ZONE_STORE=sqlite picks it
// (pickSQLite): the wiki in the database wiki.db in the wiki's folder,
// beside .zone, opened through the opener internal/store keeps (store.UseStore):
// the server and the commands run on it, the access checks asking its
// history (a name's past, a wiki's lost users).

//go:build sqlitestore

package main

import (
	"context"
	"fmt"
	"strings"
	"zonewiki/internal/sqlitestore"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

func init() { pickStore = pickSQLite }

// sqliteOpener: the SQLite store as the wiki opens it: on its database
// (wiki.db in the wiki's folder), synced unless ZONE_SYNC is off; it
// keeps a history, and no remote, transfer or upkeep of its own at a
// start.
var sqliteOpener = &store.Opener{Caps: storage.Caps{History: true},
	Open: func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
		return sqlitestore.Open(context.Background(), db, rules, sqlitestore.Options{NoSync: !sync})
	}}

// pickSQLite: the store ZONE_STORE names: git (unset or git) as in
// Zonewiki's own build, or sqlite (its opener); anything else is
// refused.
func pickSQLite(getenv func(string) string) (*store.Opener, error) {
	switch v := strings.ToLower(strings.TrimSpace(getenv("ZONE_STORE"))); v {
	case "", "git":
		return nil, nil
	case "sqlite":
		return sqliteOpener, nil
	default:
		return nil, fmt.Errorf("ZONE_STORE is %q: git (the default: the wiki's files and their history in git) or sqlite (the wiki in wiki.db)", v)
	}
}
