package shared

import (
	"slices"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
)

// A removed private space's task folder is found, so a page's move
// re-points the links in its closed lists too (EveryTaskFile). Its ids
// never were taken from ClosedPrivateOwners: IDsLocked reads the task
// files of every owner alone.
func TestARemovedPrivateSpacesTasksAreFoundOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Shared) {
		storeByHand(t, cn, place.OneStore.UserFolder("alice")+"/old/_tasks/tasks.json", storeText("[]\n"))
		got := cn.closedPrivateOwners(cn.TaskFiles.EveryOwner())
		if !slices.Contains(got, taskmodel.PrivateSpaceOwner("alice", "old")) {
			t.Errorf("closed owners %v: alice's removed space old isn't among them", got)
		}
	})
}
