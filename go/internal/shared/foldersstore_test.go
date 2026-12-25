package shared

import (
	"slices"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// A removed private space's task folder is found, so a page's move
// re-points the links in its closed lists too (EveryTaskFile). Its ids
// never were taken from ClosedPrivateOwners: IDsLocked reads the task
// files of every owner alone.
func TestARemovedPrivateSpacesTasksAreFoundOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Shared) {
		accesstest.ByHand(t, cn.Access, layouttest.Private("alice", "old", "_tasks/tasks.json"), plaintest.TextPtr("[]\n"))
		foldersStoresSplit(t, cn)
		got := cn.closedPrivateOwners(cn.TaskFiles.EveryOwner())
		if !slices.Contains(got, taskmodel.PrivateSpaceOwner("alice", "old")) {
			t.Errorf("closed owners %v: alice's removed space old isn't among them", got)
		}
	})
}

// foldersStoresSplit: alice's folder ~/alice/old, made by hand, read as a
// store of the wiki where git keeps it (the SQLite store keeps the wiki
// whole).
func foldersStoresSplit(t *testing.T, cn *Shared) {
	t.Helper()
	if !storetest.KeptWhole() {
		accesstest.ByHand(t, cn.Access, layouttest.Private("alice", "old", "a.md"), plaintest.TextPtr("# A\n")) // the router lists a store below ~/alice by what its top holds
		accesstest.ByHand(t, cn.Access, layouttest.Private("alice", "bare", "a.md"), plaintest.TextPtr("# A\n"))
		accesstest.ByHand(t, cn.Access, layouttest.Own("alice", "_tasks/tasks.json"), plaintest.TextPtr("[]\n"))
		cn.SplitStores([]storage.StoreKey{"main", "~/alice/home", "~/alice/old", "~/alice/bare"})
	}
}
