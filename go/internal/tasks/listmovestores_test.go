package tasks

import (
	"errors"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// On two roots a list's move from the main space to dev is one landing
// over both stores (the two registries and the task files), refused as
// one across stores: nothing is committed in either store, so no commit
// "Move list #board to …" lands in one naming the other; the list and
// its task stay in main. Its words across stores come with the sequence
// pieces (ListMovedAway, ListMovedHere).
func TestListMoveAcrossStoresCommitsNothing(t *testing.T) {
	tk := r5MarkSplit(t)
	withGroups(t, tk, nil, "alice:dev")
	ph := sharedtest.HoldPages(t, tk)
	alice := access.AsUser("alice")
	mustList(t, ph, tk, "alice", "board", false)
	task := newTestTask(t, ph, tk, "alice", "Own", false, "list", "board")
	heads := map[storage.StoreKey]storage.Version{}
	for _, key := range []storage.StoreKey{"main", "dev"} {
		heads[key] = r5MarkHead(t, tk, key)
	}
	_, asked := tk.SetListPlaceOp(ph, alice, "board", "dev", "", "")
	_, err := tk.SetListPlaceOp(ph, alice, "board", "dev", askDigest(t, asked), "")
	if !errors.Is(err, storage.ErrAcrossStores) {
		t.Errorf("the move across stores: %v, want it refused as across stores", err)
	}
	for key, head := range heads {
		if got := r5MarkHead(t, tk, key); got != head {
			t.Errorf("%s committed: head %s, was %s", key, got, head)
		}
	}
	if tk.TaskFiles.ReadLists(taskmodel.SharedOwner()).Find("board") == nil || tk.TaskFiles.ReadLists(taskmodel.SpaceOwner("dev")).Find("board") != nil {
		t.Error("the list moved")
	}
	if got := openByID(tk, "alice")[task.ID]; got == nil || got.Owner != taskmodel.SharedOwner() {
		t.Errorf("its task: %+v", got)
	}
}
