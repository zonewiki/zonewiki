// The SQLite store in the build with the tag sqlitestore (go build -tags
// sqlitestore), never in Zonewiki's own build: this file and
// internal/sqlitestore alone name the store and its driver
// (TestOnlyTheTaggedBuildHasTheDriver). ZONE_STORE=sqlite picks it
// (pickSQLite): the wiki in the database wiki.db in the wiki's folder,
// beside .zone, opened through internal/store's OpenStore (wiki.UseStore). Until the
// access checks ask it for a name's past (B6.8b1b), a start on it is
// refused (errSQLiteNotYet).

//go:build sqlitestore

package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"zonewiki/internal/sqlitestore"
	"zonewiki/internal/storage"
	"zonewiki/internal/wiki"
)

func init() { pickStore = pickSQLite }

// errSQLiteNotYet: a start on the SQLite store, refused: the checks of a
// name's past (a removed user's or space's name taken anew) and of a
// wiki's lost users still read git's history.
var errSQLiteNotYet = errors.New("the SQLite store can't serve yet: access checks still need git's history")

// sqliteOpener: the SQLite store as the wiki opens it: on its database
// (wiki.db in the wiki's folder), synced unless ZONE_SYNC is off; it
// keeps a history, and no remote, transfer or upkeep of its own at a
// start.
var sqliteOpener = &wiki.Opener{Caps: storage.Caps{History: true},
	Open: func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
		return sqlitestore.Open(context.Background(), db, rules, sqlitestore.Options{NoSync: !sync})
	}}

// pickSQLite: the store ZONE_STORE names: git (unset or git) as in
// Zonewiki's own build, or sqlite (its opener, refused for now:
// errSQLiteNotYet); anything else is refused.
func pickSQLite(getenv func(string) string) (*wiki.Opener, error) {
	switch v := strings.ToLower(strings.TrimSpace(getenv("ZONE_STORE"))); v {
	case "", "git":
		return nil, nil
	case "sqlite":
		return sqliteOpener, errSQLiteNotYet
	default:
		return nil, fmt.Errorf("ZONE_STORE is %q: git (the default: the wiki's files and their history in git) or sqlite (the wiki in wiki.db)", v)
	}
}
