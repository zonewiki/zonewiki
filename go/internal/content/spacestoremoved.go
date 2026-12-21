// A space's store renamed by Share… or Make private under SpaceStores
// (spaces' spacemove.go): the pages' and tasks' parts of its steps,
// asked by the operation before its intent was written (who moves,
// that they may), so none asks again.
package content

import (
	"zonewiki/internal/access"
	"zonewiki/internal/pages"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
)

// SpaceStoreRekeyed: step 3's part of the tasks, under the operation's
// locks: the task files' mark of the store renamed from → to carried to
// its new key (RekeyTasksMark).
func (cn *Content) SpaceStoreRekeyed(from, to storage.StoreKey) {
	cn.RekeyTasksMark(from, to)
}

// SpaceStoreOwn: step 4, the one commit in the store renamed old → new
// by user in the words message (LandSpaceOwn): its pages' own addresses,
// the home home gives a text, and its tasks (SpaceRenamedTasksLocked:
// shared with owner to or made no one's, its lists of lists given
// owners, their texts' own addresses re-pointed by RekeyedTaskText).
func (cn *Content) SpaceStoreOwn(ph shared.PagesHeld, user access.Asker, old, new, message string, home func(string, bool) (string, bool), from, to access.Owner, lists []string) error {
	if err := cn.CheckHeld(ph, "SpaceStoreOwn"); err != nil {
		return err
	}
	r := pages.StoreRename{Old: old, New: new, From: from, To: to}
	tasks := func() (taskfiles.TaskLanding, error) {
		return cn.SpaceRenamedTasksLocked(user, to, lists, func(s string) string { return cn.RekeyedTaskText(user, to, s, r) })
	}
	return cn.LandSpaceOwn(ph, user, r, message, home, tasks)
}

// SpaceStoreElsewhere: step 5 of the store renamed old → new by user,
// its tasks' owner from → to: the links to old elsewhere re-pointed
// (RepointRekeyed: left, something wasn't), the watches carried
// (WatchesMoved) and the lists' follows (SpaceListFollowsMoved); a
// user's watches or follows that couldn't be carried count as left too.
func (cn *Content) SpaceStoreElsewhere(ph shared.PagesHeld, user access.Asker, old, new string, from, to access.Owner) (left bool, err error) {
	if err := cn.CheckHeld(ph, "SpaceStoreElsewhere"); err != nil {
		return false, err
	}
	_, left, err = cn.RepointRekeyed(ph, user, pages.StoreRename{Old: old, New: new, From: from, To: to})
	watches := cn.WatchesMoved(user, nil, old, new, true)
	follows := cn.SpaceListFollowsMoved(from, to)
	return left || !watches || !follows, err
}
