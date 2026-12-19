package gitstore

import (
	"context"
	"slices"
	"testing"
	"zonewiki/internal/router/routertest"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// throughDev: the wiki's folder the stores of the prefix adapter's runs
// hold (the router's under).
const throughDev = "dev"

// throughGit: st as the router's prefix adapter of throughDev hands it
// out, seen again with the kits' rels (routertest.Through).
func throughGit(st storage.Store) storage.Store { return routertest.Through(throughDev, st) }

// throughOf: the git store under through, a store throughGit handed out.
func throughOf(through any) *Store {
	if c, ok := routertest.Under(through).(gitContractStore); ok {
		return c.Store
	}
	return routertest.Under(through).(*Store)
}

// throughRules: the kit's rules, through the wiki's names and back.
func throughRules(rules storage.NameRules) storage.NameRules {
	return routertest.ThroughRules(throughDev, rules)
}

// throughLandStore: gitLandStore through the prefix adapter, with the
// test hooks of TestGitstoreHoldsTheStoresContract's (gitContractStore).
func throughLandStore(t *testing.T, rules storage.NameRules, hooks storage.Hooks, files map[string]string) storage.Pages {
	st, _ := gitLandStore(t, throughRules(rules), routertest.ThroughHooks(throughDev, hooks), files)
	return throughGit(gitContractStore{st})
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

// A space's store under the router's prefix adapter holds a folder named
// like a file system's own as any other (review 2, finding 1): the wiki's
// dev/lost+found/a is listed and read, though at the store's top.
func TestGitstoreUnderTheAdapterHoldsDevLostFound(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := gitstoreWith(t, storagetest.Rules().Below(throughDev), map[string]string{"lost+found/a.md": "# A\n", "b.md": "# B\n"})
	wiki := routertest.Wiki(throughDev, st)
	var names []string
	if err := wiki.Names(ctx, storage.Under(throughDev), func(slug string) bool { names = append(names, slug); return true }); err != nil || !slices.Equal(names, []string{"dev/b", "dev/lost+found/a"}) {
		t.Errorf("Names(Under(dev)): %q, %v", names, err)
	}
	if text, _, err := wiki.Read(ctx, "dev/lost+found/a"); err != nil || text != "# A\n" {
		t.Errorf("Read dev/lost+found/a: %q, %v", text, err)
	}
}
