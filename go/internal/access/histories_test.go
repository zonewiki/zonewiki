package access

import (
	"context"
	"errors"
	"os"
	"path/filepath"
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

// A rel's history is its own store's, found by the rel alone; a rel of no
// store has none (ErrNotExist), and one whose store can't be opened (dev's
// folder gone) is another error: never a rel that has none.
func TestHistoryOfRelIsItsStores(t *testing.T) {
	ac, devHead := historyByRelAccess(t)
	for rel, store := range map[string]storage.StoreKey{"dev/b.md": "dev", "main/a.md": "main"} {
		key, h, err := ac.HistoryOfRel(rel)
		mustDo(t, err)
		if got := historiesHead(t, h); key != store || (string(got) == devHead) != (store == "dev") {
			t.Errorf("%s: the store %s, head %s", rel, key, got)
		}
	}
	if _, h, err := ac.HistoryOfRel("top.md"); h != nil || !errors.Is(err, storage.ErrNotExist) {
		t.Errorf("a rel of no store: %v, %v", h, err)
	}
	historiesSplitAway(t, ac)
	if _, h, err := ac.HistoryOfRel("dev/b.md"); h != nil || err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("a rel of a store that can't be opened: %v, %v", h, err)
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
