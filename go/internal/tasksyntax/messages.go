// Messages of the task syntax and the lists' names (tasksyntax.go,
// tasklists.go): a part of the catalog (go/guards/messages_guard_test.go), in the
// order of their calls. MsgSpaceMain is the wiki's too.

package tasksyntax

import (
	"zonewiki/internal/said"
)

// A write that would move a shared task out of the shared lists
// (ErrSharedListed, ErrSharedStays).
const (
	msgListSharedTaskListed said.Message = "A shared task is always in a list: move it to another shared list"
	msgListSharedTaskStays  said.Message = "A shared task stays shared: others have seen it. Make a new task in your private list and copy the text"
)

// A list's name (CheckListName).
const (
	msgListNameMissing  said.Message = "A list needs a name"
	msgListNameBadChars said.Message = "A list's name can't contain [ ] , | = / \" \\ or a line break"
	msgListNameTooLong  said.Message = "A list's name has at most 60 characters"
	msgListNameLock     said.Message = "A list's name can't contain a lock sign: a lock marks what only you see. Choose a name without it"
	msgListNameInbox    said.Message = "A list can't be called %s: that names the Inbox, the tasks in no list"
	msgListNameView     said.Message = "A list can't be called %s: that names %s"
	msgListNameStore    said.Message = "A list can't be called %s: the wiki keeps its own files under that name"
)

const (
	msgListPlaceGroup        said.Message = "the space %s"
	msgListPlacePrivateSpace said.Message = "the private space %s"
)

// Changing a list itself, as a member who is no owner (NotOwnerMsg): of
// a list no one owns, of one with owners.
const (
	msgListNotOwnerSpace said.Message = "#%s is changed by the owners of its space: its tasks are yours to change, the list itself (its name, its settings, deleting it) is not."
	msgListNotOwner      said.Message = "#%s is %s's list: its tasks are yours to change, the list itself (its name, its settings, deleting it) is theirs and its space's owners'."
	msgListOwnersAnd     said.Message = "%s's and %s"
)

// A list's place in words (PlaceWords), and an embed's settings
// (CheckEmbedSettings, ValidSettings). MsgSpaceMain: the main space as a
// place, which the wiki says too.
const (
	MsgSpaceMain                said.Message = "the main space"
	msgTaskEmbedValueInvalid    said.Message = "Not a value for %s: %q"
	msgTaskEmbedNotSetting      said.Message = "Not a setting: %q"
	msgTaskEmbedLimitInvalid    said.Message = "The limit is a number from 1 to 99"
	msgTaskEmbedHomeInvalid     said.Message = "home is off (the list's tasks are left out of My tasks) or not set"
	msgTaskEmbedAssigneeInvalid said.Message = "Not a value for assignee: user names, me or none, as a|b (either) or -a (not theirs)"
	msgTaskEmbedPageChanged     said.Message = "The page has changed since. Reload it and try again."
)

// A view's tabs (CheckTabs, ErrTabsChanged).
const (
	msgTabNameInvalid   said.Message = "A tab's name has 1 to 30 characters, without [ ] ` or a line break"
	msgTabOpenHasMore   said.Message = "The Open tab shows every open task: it has a name and a WIP limit, nothing else"
	msgTabFilterInvalid said.Message = "A tab's filter has at most 300 characters, without [ ] ` or a line break"
	msgTabNameTaken     said.Message = "Two tabs are called %s: each tab has a name of its own"
	msgTabsOwnNoOpen    said.Message = "Your own tabs of All tasks are filter tabs: the Open tab is everyone's"
	msgTabsOpenOnce     said.Message = "A set of tabs has the Open tab once"
	msgTabsTooMany      said.Message = "A set has at most %d tabs besides Open"
	msgTabsChanged      said.Message = "The tabs were changed meanwhile. Reload the page and try again."
)
