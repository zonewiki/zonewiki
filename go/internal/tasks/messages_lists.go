// Messages of the task lists (listviews.go, tasklists.go, listmove.go,
// listfollow.go), in the order of their calls.

package tasks

import "zonewiki/internal/access"

// Reordering My tasks (ReorderMine, PositionMine).
const (
	msgListMineNoPrivate  message = "This connection wasn't given your private tasks, and the order of My tasks is kept with them"
	msgListMineNotInOrder message = "Only an open task that is in My tasks has a place in its order"
)

// Saving one's own tabs of a list (SetOwnListTabs).
const msgListPrivateOwnTabs message = "A private list's tabs are the list's own: change them, not tabs of yours"

// A space's list (cleanGroup).
const (
	msgListGroupUnknown   message = "%q is no group's name"
	msgListGroupNotMember         = access.MsgListGroupNotMember
)

// Making a list (CreateListOp).
const (
	msgListPrivateNameless message = "Only a signed-in user has private lists"
	msgListNoPrivateSpace          = access.MsgListNoPrivateSpace
	msgListExists          message = "There is a list #%s already"
)

// Giving a list the name general where the asker doesn't own the place
// (generalNameRefused): making or renaming one; bringing one there by
// Who sees… or Make shared…, where no name is chosen.
const (
	MsgListGeneralNotOwner     message = "#%s takes the tasks of %s that lose their list, so only the space's owners give a list that name: choose another name, or ask one of them"
	MsgListGeneralMoveNotOwner message = "#%s would take the tasks of %s that lose their list, so only the space's owners bring a list of that name there: rename the list first, choose another space, or ask one of them"
)

// Bringing a list to others by Who sees… or Make shared… while its name has
// a lock (broughtNameRefused).
const msgListLockMove message = "#%s has a lock sign in its name, which marks what only you see: rename the list first, then share or move it"

// Renaming a list (ListRenameAsked, PlanListRename, ScanPages).
const (
	msgListRenameUnchanged message = "The list is already called #%s"
	msgListRenameExists    message = "There is a list #%s already. To make the two one, delete #%s and move its tasks there."
	msgListsChanged        message = "The lists have changed since. Reload and try again."
	// msgListMoveInPart: a list's move across stores made in part
	// (shared.ErrTasksMadeInPart): in its new place, not yet out of its
	// old one; moved again, it would be refused until that is done.
	msgListMoveInPart message = "The list is in its new place but not yet out of its old one: Zonewiki finishes the move at its next start (or an admin does, where the old place changed meanwhile). Don't move it again."
)

// Deleting a list (ListDeleteAsked, planListDelete, listDeleteTarget).
const (
	msgListDeleteSameTarget  message = "Move its tasks to another list"
	msgListDeleteNeedsTarget message = "A shared task is always in a list: name the list the tasks of #%s go to"
)

// Sharing a private list (ShareListOp).
const (
	msgListSharedAlready message = "#%s is shared already"
	msgListSharedExists  message = "There is a list #%s in %s already: rename yours first, or delete it and move its tasks there"
)

// Pinning a list (PinListOp).
const (
	msgListPinInvalid message = "pin is 0, 1 or first"
)

// Giving a shared list to another place (SetListPlaceOp); the place in
// words (tasksyntax.PlaceWords): a made space's, a private space's (Make private's
// list moves), the main space's (tasksyntax.MsgSpaceMain).
const (
	msgListPlacePrivate   message = "#%s is private, yours alone: Make shared… gives it to the main space or to another space"
	msgListPlaceUnchanged message = "#%s is %s's already"
	MsgListPlaceTaken     message = "There is a list #%s in %s already. To make the two one, delete this one and move its tasks there."
)

// Following a list (FollowListOp).
const (
	msgListFollowNameless message = "Only a signed-in user follows a list"
	msgListFollowPrivate  message = "#%s is a private list, yours alone: there is no one else's news to follow"
)

// Changing All tasks: its settings, everyone's tabs (AllTasksRefused).
const (
	msgAllTasksNotOwner message = "The settings of All tasks are changed by the owners of the main space"
)
