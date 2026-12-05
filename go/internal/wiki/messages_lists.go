// Messages of the task lists (tasklists.go, listfollow.go), in the order of
// their calls.

package wiki

// Reordering My tasks (ReorderMine, PositionMine).
const (
	msgListMineNoPrivate  message = "This connection wasn't given your private tasks, and the order of My tasks is kept with them"
	msgListMineNotInOrder message = "Only an open task that is in My tasks has a place in its order"
)

// A write that would make private tasks shared, or move a shared task out
// of the shared lists (shareNeeded, ErrSharedListed, errSharedStays).
const (
	msgListShareNeeded      message = "%s would be shared: who is in the space of its list will see it. Say so to go on (share)"
	msgShareTheTask         message = "The task"
	msgShareTheTasksOf      message = "The tasks of #%s"
	msgListSharedTaskListed message = "A shared task is always in a list: move it to another shared list"
	msgListSharedTaskStays  message = "A shared task stays shared: others have seen it. Make a new task in your private list and copy the text"
)

// A list's name (checkListName).
const (
	msgListNameMissing  message = "A list needs a name"
	msgListNameBadChars message = "A list's name can't contain [ ] , | = / \" \\ or a line break"
	msgListNameTooLong  message = "A list's name has at most 60 characters"
	msgListNameInbox    message = "A list can't be called %s: that names the Inbox, the tasks in no list"
	msgListNameGeneral  message = "A list can't be called general: each space's general is made for the tasks that lose their list"
)

// A space's list (cleanGroup).
const (
	msgListGroupNoUsers   message = "A space's list needs users: this wiki has none"
	msgListGroupUnknown   message = "%q is no group's name"
	msgListGroupNotMember message = "You aren't in a space called %s: a space's list is its members', and you wouldn't see it"
)

// A commit's message about a list to who doesn't see where it wrote (HideNames).
const msgListChangedHidden message = "A list changed"

// A list or a task put into the main space by who isn't in it (MayPutAt).
const (
	msgNotInMain message = "You aren't in the main space: its lists and tasks are its members', and you wouldn't see them"
)

// Making a list (CreateListOp).
const (
	msgListPrivateNoUsers message = "A private list needs users: this wiki has none"
	msgListPrivateGroup   message = "A private list is yours alone: a space's list is its members'"
	msgListExists         message = "There is a list #%s already"
)

// Making a list through the task API (the web's apiNewList): for and
// private: true naming two places.
const MsgListForAndPrivate message = "Give for or private: true, not both: private: true is for: \"private\""

// Renaming a list (ListRenameAsked, PlanListRename, scanPages).
const (
	msgListRenameUnchanged  message = "The list is already called #%s"
	msgListSpaceGeneralKept message = "A space's #general keeps its name: move its tasks to another list and delete it instead"
	msgListRenameExists     message = "There is a list #%s already. To make the two one, delete #%s and move its tasks there."
	msgListsChanged         message = "The lists have changed since. Reload and try again."
)

// Deleting a list (ListDeleteAsked, PlanListDelete, deleteNarrows).
const (
	msgListDeleteSameTarget  message = "Move its tasks to another list"
	msgListDeleteNeedsTarget message = "With users a shared task is always in a list: name the list the tasks of #%s go to"
	msgListDeleteNarrows     message = "%s would no longer see the tasks of #%s: #%s is for fewer people. Only who made a task, or an admin, moves it there: move them to a list as wide"
	msgListDeleteAsk         message = "%s assigned to %s, who don't see #%s. The tasks keep their names and count as unassigned there, to hand on; for them again, they are theirs as before. Delete again to go on."
	msgListDeleteAskOne      message = "%s assigned to %s, who doesn't see #%s. The tasks keep their names and count as unassigned there, to hand on; for them again, they are theirs as before. Delete again to go on."
)

// Sharing a private list (ShareListOp).
const (
	msgListSharedAlready message = "#%s is shared already"
	msgListSharedExists  message = "There is a shared list #%s already: rename yours first, or delete it and move its tasks there"
)

// Pinning a list (PinListOp).
const (
	msgListPinInvalid message = "pin is 0, 1 or first"
)

// Giving a shared list to another place (SetListPlaceOp); the place in
// words (placeWords): a made space's, the main space's (msgSpaceMain).
const (
	msgListPlacePrivate   message = "#%s is private, yours alone: Make shared… gives it to the main space or to another space"
	msgListPlaceUnchanged message = "#%s is %s's already"
	msgListPlaceGeneral   message = "#general stays in its place: move its tasks to another list instead"
	msgListPlaceTaken     message = "There is a list #%s in %s already. To make the two one, delete this one and move its tasks there."
	msgListPlaceAsk       message = "%s assigned to %s, who will no longer see the list. The tasks keep their names and count as unassigned here, to hand on; in the space again, they are theirs as before. Save again to go on."
	msgListPlaceGroup     message = "the space %s"
)

// The open tasks that would be given to someone who doesn't see where
// they go (outsideTasks), one or more, of a list or here: the start of
// msgListDeleteAsk and msgListPlaceAsk.
const (
	msgOutsideTasksOne message = "1 open task %s is"
	msgOutsideTasks    message = "%d open tasks %s are"
	msgOutsideOfList   message = "of #%s"
	msgOutsideHere     message = "here"
)

// Following a list (FollowListOp).
const (
	msgListFollowNoUsers message = "This wiki has no users, so nobody follows a list"
	msgListFollowPrivate message = "#%s is a private list, yours alone: there is no one else's news to follow"
)

// Changing a list itself, as a member who is no owner (notOwnerMsg): of
// a list no one owns, of one with owners.
const (
	msgListNotOwnerSpace message = "#%s is changed by the owners of its space: its tasks are yours to change, the list itself (its name, its settings, deleting it) is not."
	msgListNotOwner      message = "#%s is %s's list: its tasks are yours to change, the list itself (its name, its settings, deleting it) is theirs and its space's owners'."
	msgListOwnersAnd     message = "%s's and %s"
)
