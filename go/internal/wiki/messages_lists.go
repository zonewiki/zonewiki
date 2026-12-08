// Messages of the task lists (tasklists.go, listfollow.go), in the order of
// their calls.

package wiki

// Reordering My tasks (ReorderMine, PositionMine).
const (
	msgListMineNoPrivate  message = "This connection wasn't given your private tasks, and the order of My tasks is kept with them"
	msgListMineNotInOrder message = "Only an open task that is in My tasks has a place in its order"
)

// A write that would move a shared task out of the shared lists
// (ErrSharedListed, errSharedStays).
const (
	msgListSharedTaskListed message = "A shared task is always in a list: move it to another shared list"
	msgListSharedTaskStays  message = "A shared task stays shared: others have seen it. Make a new task in your private list and copy the text"
)

// A list's name (checkListName).
const (
	msgListNameMissing  message = "A list needs a name"
	msgListNameBadChars message = "A list's name can't contain [ ] , | = / \" \\ or a line break"
	msgListNameTooLong  message = "A list's name has at most 60 characters"
	msgListNameInbox    message = "A list can't be called %s: that names the Inbox, the tasks in no list"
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
	msgListNoPrivateSpace message = "You have no private space called %s"
	msgListExists         message = "There is a list #%s already"
)

// Giving a list the name general where the asker doesn't own the place
// (generalNameRefused): making or renaming one; bringing one there by
// Who sees… or Make shared…, where no name is chosen.
const (
	msgListGeneralNotOwner     message = "#%s takes the tasks of %s that lose their list, so only the space's owners give a list that name: choose another name, or ask one of them"
	msgListGeneralMoveNotOwner message = "#%s would take the tasks of %s that lose their list, so only the space's owners bring a list of that name there: rename the list first, choose another space, or ask one of them"
)

// Making a list through the task API (the web's apiNewList): for and
// private: true naming two places.
const MsgListForAndPrivate message = "Give for or private: true, not both: private: true is for: \"private\""

// Renaming a list (ListRenameAsked, PlanListRename, scanPages).
const (
	msgListRenameUnchanged message = "The list is already called #%s"
	msgListRenameExists    message = "There is a list #%s already. To make the two one, delete #%s and move its tasks there."
	msgListsChanged        message = "The lists have changed since. Reload and try again."
)

// Deleting a list (ListDeleteAsked, PlanListDelete, listDeleteTarget).
const (
	msgListDeleteSameTarget  message = "Move its tasks to another list"
	msgListDeleteNeedsTarget message = "With users a shared task is always in a list: name the list the tasks of #%s go to"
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
// words (placeWords): a made space's, a private space's (Make private's
// list moves), the main space's (msgSpaceMain).
const (
	msgListPlacePrivate      message = "#%s is private, yours alone: Make shared… gives it to the main space or to another space"
	msgListPlaceUnchanged    message = "#%s is %s's already"
	msgListPlaceTaken        message = "There is a list #%s in %s already. To make the two one, delete this one and move its tasks there."
	msgListPlaceGroup        message = "the space %s"
	msgListPlacePrivateSpace message = "the private space %s"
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
