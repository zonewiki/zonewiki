package access

import (
	"context"
	"os/exec"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// historyByRelAccess: an Access whose wiki is on two roots, the stores
// main and dev (Data/main, Data/dev in a store per space, each its own
// repository holding its first commit), with a page in each; then b's
// second version landed in dev, whose version it answers. Users alice
// and bob. Skipped without git, or where the wiki is kept in another
// store (one store whole).
func historyByRelAccess(t *testing.T) (ac *Access, devHead string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || storetest.KeptWhole() {
		t.Skip("no git, or the wiki kept in another store")
	}
	ac = testAccess(t, map[string]string{"main/a": "# A\n", "dev/b": "# B\n"})
	withUsers(t, ac, "alice", "bob")
	ac.SplitStores([]storage.StoreKey{"main", "dev"})
	storetest.GitOn(t, ac.Store)
	ac.HistoryKeys() // the pages opened: a landing asks them
	text := "# B\nmore\n"
	landed, err := ac.LandWrites(context.Background(), store.Landing{User: "alice", Message: "Edit b",
		Writes: []storage.Write{{Rel: "dev/b.md", Text: &text}}})
	mustDo(t, err)
	return ac, string(landed.Version)
}

// On two roots the past of a file or a folder is asked of its store, a
// folder in any case where asked so (FolderHasHistory's "Dev" finds
// dev's past); a file in no store has none.
func TestHistoryByRelHistoryHasAsksTheStore(t *testing.T) {
	ac, _ := historyByRelAccess(t)
	for _, ask := range []storage.LogAsk{{Rel: "dev/b.md"}, {In: storage.Under("dev")}, {In: storage.Under("Dev"), Fold: true}} {
		if !ac.HistoryHas(ask) {
			t.Errorf("HistoryHas(%+v): no past", ask)
		}
	}
	if ac.HistoryHas(storage.LogAsk{Rel: "top.md"}) || ac.HistoryHas(storage.LogAsk{In: storage.Under("ops")}) {
		t.Error("HistoryHas: a file or folder in no store has a past")
	}
}
