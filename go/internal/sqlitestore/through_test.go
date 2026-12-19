//go:build sqlitestore

package sqlitestore

import (
	"sync"
	"testing"
	"zonewiki/internal/router/routertest"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// throughDev: the wiki's folder the stores of the prefix adapter's runs
// hold (the router's under).
const throughDev = "dev"

// throughStores: the SQLite store under each store throughSQLite handed
// out.
var throughStores sync.Map

// throughSQLite: s as the router's prefix adapter of throughDev hands it
// out, seen again with the kits' rels (routertest.Through).
func throughSQLite(s *Store) storage.Store {
	through := routertest.Through(throughDev, s)
	throughStores.Store(through, s)
	return through
}

// throughOf: the SQLite store under through, one throughSQLite handed
// out.
func throughOf(through any) *Store {
	s, _ := throughStores.Load(through)
	return s.(*Store)
}

// throughWith: sqliteWith through the prefix adapter.
func throughWith(t *testing.T, rules storage.NameRules, hooks storage.Hooks, files map[string]string) storage.Pages {
	return throughSQLite(sqliteWith(t, routertest.ThroughRules(throughDev, rules), routertest.ThroughHooks(throughDev, hooks), files))
}

// The SQLite store holds every contract through the router's prefix
// adapter, as the git store does (gitstore's through_test.go).
func TestSqlitestoreHoldsTheContractsThroughThePrefixAdapter(t *testing.T) {
	t.Parallel()
	unlistable := func(t *testing.T, st storage.Pages, rel string) { sqliteUnlistable(t, throughOf(st), rel) }
	pages := func(t *testing.T, rules storage.NameRules, files map[string]string) storage.Pages {
		return throughWith(t, rules, storage.Hooks{}, files)
	}
	t.Run("Pages", func(t *testing.T) { t.Parallel(); storagetest.RunPages(t, pages, unlistable) })
	t.Run("Store", func(t *testing.T) {
		t.Parallel()
		storagetest.RunStore(t, "sqlite", throughWith, unlistable,
			func(t *testing.T, st storage.Pages, rel string) { sqliteFilesFailing(t, throughOf(st), rel) })
	})
	t.Run("Grep", func(t *testing.T) { t.Parallel(); storagetest.RunGrep(t, pages, unlistable) })
	t.Run("History", func(t *testing.T) {
		t.Parallel()
		kit := sqliteHistoryKit
		kit.Make = func(t *testing.T, rules storage.NameRules, steps []storagetest.HistoryStep, unversioned map[string]string) (storage.History, []storage.Version) {
			h, vs := sqliteHistoryMake(t, routertest.ThroughRules(throughDev, rules), steps, unversioned)
			return throughSQLite(h.(*Store)), vs
		}
		kit.Break = func(t *testing.T, h storage.History) { sqliteHistoryKit.Break(t, throughOf(h)) }
		kit.LoseVersion = func(t *testing.T, h storage.History, v storage.Version) {
			sqliteHistoryKit.LoseVersion(t, throughOf(h), v)
		}
		kit.LoseText = func(t *testing.T, h storage.History, v storage.Version, rel string) {
			sqliteHistoryKit.LoseText(t, throughOf(h), v, rel)
		}
		storagetest.RunHistory(t, kit)
	})
	t.Run("HistoryWriters", func(t *testing.T) {
		t.Parallel()
		storagetest.RunHistoryWriters(t, "sqlite", throughWith, func(t *testing.T, st storage.Pages, rel, text string) {
			sqliteHandEdit(t, throughOf(st), rel, text)
		})
	})
}
