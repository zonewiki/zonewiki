package gitstore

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

// throughStores: the git store under each store throughGit handed out.
var throughStores sync.Map

// throughGit: st as the router's prefix adapter of throughDev hands it
// out, seen again with the kits' rels (routertest.Through).
func throughGit(st *Store) storage.Store {
	through := routertest.Through(throughDev, st)
	throughStores.Store(through, st)
	return through
}

// throughOf: the git store under through, a store throughGit handed out.
func throughOf(through any) *Store {
	st, _ := throughStores.Load(through)
	return st.(*Store)
}

// throughRules: the kit's rules, through the wiki's names and back.
func throughRules(rules storage.NameRules) storage.NameRules {
	return routertest.ThroughRules(throughDev, rules)
}

// throughLandStore: gitLandStore through the prefix adapter.
func throughLandStore(t *testing.T, rules storage.NameRules, hooks storage.Hooks, files map[string]string) storage.Pages {
	st, _ := gitLandStore(t, throughRules(rules), routertest.ThroughHooks(throughDev, hooks), files)
	return throughGit(st)
}

// The git store holds every contract through the router's prefix
// adapter: its rels below dev, the wiki's dev/…, and back (design-router
// 1.2): a name the adapter loses or doesn't take back on the way fails
// a kit.
func TestGitstoreHoldsTheContractsThroughThePrefixAdapter(t *testing.T) {
	t.Parallel()
	unlistable := func(t *testing.T, st storage.Pages, rel string) { gitstoreUnlistable(t, throughOf(st), rel) }
	t.Run("Pages", func(t *testing.T) {
		t.Parallel()
		storagetest.RunPages(t, func(t *testing.T, rules storage.NameRules, files map[string]string) storage.Pages {
			return throughGit(gitstoreWith(t, throughRules(rules), files))
		}, unlistable)
	})
	t.Run("Store", func(t *testing.T) {
		t.Parallel()
		storagetest.RunStore(t, "git", throughLandStore, unlistable,
			func(t *testing.T, st storage.Pages, rel string) { gitstoreFilesFailing(t, throughOf(st), rel) })
	})
	t.Run("Grep", func(t *testing.T) {
		t.Parallel()
		storagetest.RunGrep(t, func(t *testing.T, rules storage.NameRules, files map[string]string) storage.Pages {
			return throughGit(gitstoreWith(t, throughRules(rules), files))
		}, unlistable)
	})
	t.Run("History", func(t *testing.T) {
		t.Parallel()
		kit := historyGitKit
		kit.Make = func(t *testing.T, rules storage.NameRules, steps []storagetest.HistoryStep, unversioned map[string]string) (storage.History, []storage.Version) {
			h, vs := historyGitMake(t, throughRules(rules), steps, unversioned)
			return throughGit(h.(*Store)), vs
		}
		kit.Break = func(t *testing.T, h storage.History) { historyGitKit.Break(t, throughOf(h)) }
		kit.LoseVersion = func(t *testing.T, h storage.History, v storage.Version) {
			historyGitKit.LoseVersion(t, throughOf(h), v)
		}
		kit.LoseText = func(t *testing.T, h storage.History, v storage.Version, rel string) {
			historyGitKit.LoseText(t, throughOf(h), v, rel)
		}
		kit.Merged = func(t *testing.T, rules storage.NameRules) (storage.History, []storage.Version) {
			h, vs := historyGitKit.Merged(t, throughRules(rules))
			return throughGit(h.(*Store)), vs
		}
		storagetest.RunHistory(t, kit)
	})
	t.Run("HistoryWriters", func(t *testing.T) {
		t.Parallel()
		storagetest.RunHistoryWriters(t, "git", throughLandStore, func(t *testing.T, st storage.Pages, rel, text string) {
			historyGitWrite(t, throughOf(st).root, rel, text)
		})
	})
}
