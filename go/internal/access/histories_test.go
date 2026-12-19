package access

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// historiesHead: the head of h (its version), failing t where it has none.
func historiesHead(t *testing.T, h storage.History) storage.Version {
	t.Helper()
	v, err := h.Head(context.Background())
	mustDo(t, err)
	return v
}

// A store key of the wiki answers its history (dev's: b's edit its head);
// a key that is none of the wiki's an error, no history.
func TestHistoriesInAnswersTheKeysHistory(t *testing.T) {
	ac, devHead := historyByRelAccess(t)
	h, err := ac.HistoryIn("dev")
	mustDo(t, err)
	if got := historiesHead(t, h); string(got) != devHead {
		t.Errorf("HistoryIn(dev): head %s, want %s", got, devHead)
	}
	if h, err := ac.HistoryIn("ops"); err == nil || h != nil {
		t.Errorf("HistoryIn(ops): %v, %v; want an error", h, err)
	}
}

// Rels over two stores are grouped by their store, the groups in the
// order of each store's first rel, each with its store's history; a rel
// of no store goes to nowhere.
func TestHistoriesRelsGroupsByStoreInFirstOrder(t *testing.T) {
	ac, devHead := historyByRelAccess(t)
	groups, nowhere, err := ac.HistoryRels([]string{"dev/b.md", "main/a.md", "top.md", "dev/c.md", "main/x.md"})
	mustDo(t, err)
	if len(groups) != 2 {
		t.Fatalf("HistoryRels: %d groups, want 2", len(groups))
	}
	if !slices.Equal(groups[0].Rels, []string{"dev/b.md", "dev/c.md"}) || !slices.Equal(groups[1].Rels, []string{"main/a.md", "main/x.md"}) {
		t.Errorf("HistoryRels: groups %v, %v", groups[0].Rels, groups[1].Rels)
	}
	if got := historiesHead(t, groups[0].History); string(got) != devHead {
		t.Errorf("dev's group: head %s, want dev's %s", got, devHead)
	}
	if got := historiesHead(t, groups[1].History); string(got) == devHead {
		t.Error("main's group: dev's history")
	}
	if !slices.Equal(nowhere, []string{"top.md"}) {
		t.Errorf("HistoryRels: nowhere %v, want top.md", nowhere)
	}
}

// A rel whose store can't be opened (dev's folder gone) ends HistoryRels
// with an error, no group nor nowhere: never a history that has none.
func TestHistoriesRelsFailsWhereAStoreCantBeOpened(t *testing.T) {
	ac, _ := historyByRelAccess(t)
	historiesSplitAway(t, ac)
	groups, nowhere, err := ac.HistoryRels([]string{"main/a.md", "dev/b.md"})
	if err == nil || groups != nil || nowhere != nil {
		t.Errorf("HistoryRels with dev gone: %v, %v, %v; want only an error", groups, nowhere, err)
	}
}

// historiesSplitAway: ac's store dev made unopenable (its folder a file),
// its pages opened again: every ask of dev's history fails.
func historiesSplitAway(t *testing.T, ac *Access) {
	t.Helper()
	dev := filepath.Join(ac.Cfg.Data, "dev")
	mustDo(t, os.Rename(dev, dev+"-away"))
	mustDo(t, os.WriteFile(dev, []byte("no store"), 0o644))
	ac.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev"})
}

// A file whose store can't be opened has a past (no proof of none); a
// scope over both stores has one where the first store asked has it.
func TestHistoriesHasAPastWhereAStoreCantSayOrTheFirstHasIt(t *testing.T) {
	ac, _ := historyByRelAccess(t)
	if !ac.HistoryHas(storage.LogAsk{In: storage.Whole()}) {
		t.Error("HistoryHas of the whole wiki on two stores: no past")
	}
	historiesSplitAway(t, ac)
	if !ac.HistoryHas(storage.LogAsk{Rel: "dev/b.md"}) {
		t.Error("HistoryHas of a file whose store can't be opened: no past")
	}
}

// A list change named by no version, with a file bob doesn't see among
// those it touched (alice's, ~/alice/home on two roots), is hidden: no
// history to read it in.
func TestHistoriesListChangeOfNoVersionHidden(t *testing.T) {
	ac, _ := historyByRelAccess(t)
	if !ac.listChangeHidden(AsUser("bob"), storage.VersionAt{}, "Edit #hiring", []string{"~/alice/home/x.md"}) {
		t.Error("listChangeHidden of no version: shown")
	}
}

// A token naming dev answers dev's history and the version as dev names
// it; a bare id with two stores, a store none of the wiki's and one
// not in the form are alike no version.
func TestHistoryOfVersionAsksTheTokensStore(t *testing.T) {
	ac, devHead := historyByRelAccess(t)
	v, h, ok := ac.HistoryOfVersion(devHead[:7] + "@dev")
	if !ok || v != (storage.VersionAt{Store: "dev", ID: storage.Version(devHead[:7])}) {
		t.Fatalf("HistoryOfVersion of dev's head: %+v, %v", v, ok)
	}
	if got := historiesHead(t, h); string(got) != devHead {
		t.Errorf("HistoryOfVersion(@dev): head %s, want dev's %s", got, devHead)
	}
	for _, text := range []string{devHead, devHead + "@ops", devHead + "@Dev", "@dev"} {
		if v, h, ok := ac.HistoryOfVersion(text); ok || h != nil || !v.IsZero() {
			t.Errorf("HistoryOfVersion(%q): %+v, %v; want none", text, v, ok)
		}
	}
}
