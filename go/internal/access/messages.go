// Messages of the access layer: the texts its refusals and answers say,
// a part of the catalog (go/messages_guard_test.go). Those the wiki says
// too are exported, and the wiki's catalog names them (msgNoPage =
// access.MsgNoPage).

package access

import (
	"zonewiki/internal/said"
)

// Who changes nothing and is told so when they try (WriteRefused), and
// who wasn't given a private place, making something in it (LacksPrivate).
const (
	// MsgVisitor: what a visitor is told about what only users do.
	MsgVisitor said.Message = "Sign in to do this: without an account you can only read this wiki."
	// MsgReadOnly: what a viewer is told when they try to change something
	// shared.
	MsgReadOnly said.Message = "You can read this wiki but not change it: you are a viewer. Ask an admin of this wiki."
	// MsgReadOnlyConnection: what an assistant is told when it tries to change
	// something through a connection that only reads.
	MsgReadOnlyConnection said.Message = "This connection only reads: whoever connected you chose that. Nothing was changed. " +
		"Tell them what you would have written; to let you write, they end this connection on Connect an assistant and connect you again."
	// MsgNoPrivate: what an asker that wasn't given the private pages
	// (LacksPrivate) is told when it would make or change something private.
	MsgNoPrivate said.Message = "This connection wasn't given your private pages, notes and tasks, so it can make none: " +
		"what it made there it couldn't see again. Use a shared page or a shared list (a task without a list goes to the private Inbox)."
)

// Names in a row, more of them than are named (NamesOr): the names, how
// many more.
const (
	msgNamesAndOthers said.Message = "%s and %d others"
)

// Names in a row, the last after "and" (NamesAnd), and people too many to
// name (people): the names before the last, the last; how many.
const (
	msgNamesAnd said.Message = "%s and %s"
)

// A space's list (cleanGroup).
const (
	MsgListGroupNotMember said.Message = "You aren't in a space called %s: a space's list is its members', and you wouldn't see it"
)

// A commit's message about a list to who doesn't see where it wrote (HideNames).
const MsgListChangedHidden said.Message = "A list changed"

// A list or a task put into the main space by who isn't in it (MayPutAt).
const (
	msgNotInMain said.Message = "You aren't in the main space: its lists and tasks are its members', and you wouldn't see them"
)

// Making a list (CreateListOp).
const (
	MsgListNoPrivateSpace said.Message = "You have no private space called %s"
)

// Linking to a new page in a folder (LinkNewOp).
const (
	MsgNoPage said.Message = "No page %q"
)

// Moving a place's folder whole (FolderMoveRefused).
const (
	msgPlaceFolderCantBePage   said.Message = "Nothing was moved: %s can't be a page (a folder on the way is a link, or a name the files can't have)."
	msgPlaceFolderUnlisted     said.Message = "Nothing was moved: the pages in %s couldn't all be read, so where each would land can't be checked. Try again, or ask whoever runs this wiki to look at its folder."
	msgPlaceFolderWouldBeGuide said.Message = "Nothing was moved: %s would be a page a guide pulls in, which every user's assistant follows, so only an admin of this wiki changes it. Choose another name, or ask an admin."
)

// Removing what is left of a place's folder (RemovePlaceFolder).
const (
	msgPlaceFolderUnread     said.Message = "Nothing was deleted: what is in %s couldn't all be read, so it can't be deleted whole. Try again, or ask whoever runs this wiki to look at its folder."
	msgPlaceFolderChanged    said.Message = "Nothing was deleted: something in %s changed while it was being deleted. Try again."
	msgPlaceFolderNotRemoved said.Message = "Nothing was deleted from %s"
)

// Changing a guide (ReadOnlyWhy): the wiki's, a space's.
const (
	// MsgGuide: what an editor is told when they try to change a guide.
	MsgGuide said.Message = "Only an admin of this wiki can change this page: it is a guide, which every user's assistant " +
		"follows (or a page a guide pulls in). Ask an admin of this wiki."
	// MsgSpaceGuide: the same of a space's guide (the main space's folder
	// guides, a made space's), which only the space's owners change; its
	// title.
	// msgGuideUnread: a write a guide that couldn't be read may be about.
	msgGuideUnread said.Message = "Nothing was changed: a guide this may be part of couldn't be read just now, so who may change it can't be told. Try again in a moment."
	// msgGuideUnreadWhy: why a page that is no guide can't be changed while
	// one it may be part of can't be read, on its view as in a refusal.
	msgGuideUnreadWhy said.Message = "This page can't be changed just now: a guide it may be part of couldn't be read, so who may change it can't be told."
	MsgSpaceGuide     said.Message = "Only an owner of the space %s can change this page: it is a guide, which the " +
		"assistant of everyone in the space follows (or a page a guide pulls in). Ask one of its owners."
)

// Who sees what is kept in a place (PlaceWho): everyone, the main space
// without everyone in it (its title and its people, or nobody), one user,
// a group (its name and its people, or nobody), nobody.
const (
	msgPlaceWhoEveryone said.Message = "everyone who uses this wiki"
	msgPlaceWhoMain     said.Message = "the space %s (%s)"
	msgPlaceWhoGuide    said.Message = "every user of this wiki (the wiki's guide)"
	msgPlaceWhoUser     said.Message = "only %s"
	msgPlaceWhoGroup    said.Message = "@%s (%s)"
	MsgPlaceWhoNobody   said.Message = "nobody"
)

// A space as a move's question names it (SpaceWords): the main space, the
// wiki's guide (its title, its list, its list with its verb), a user's
// personal space, a list of more than eight entries, the list with its
// verb (one entry, several).
const (
	msgSpaceGuide    said.Message = "the wiki's guide, written by admins"
	msgGuideList     said.Message = "every user"
	msgGuideSees     said.Message = "every user reads"
	msgSpacePersonal said.Message = "the personal space of %s"
	msgSpaceEntries  said.Message = "%d entries"
	msgListSees      said.Message = "%s sees"
	msgListSee       said.Message = "%s see"
)

// A space's list as its mark says it where an entry reads
// (whoReadsWrites): the entries that read, and those that write, with
// their verb (one entry, several).
const (
	msgListReads  said.Message = "%s reads"
	msgListRead   said.Message = "%s read"
	msgListWrites said.Message = "%s writes"
	msgListWrite  said.Message = "%s write"
)

// A group's name and the groups a group includes (GroupsNamed, OneGroupName).
const (
	msgNoGroup said.Message = "There is no group called %s. A group is made on Groups first."
	// MsgGroupNameKept: the other names no group may have (GroupNameKept).
	MsgGroupNameKept said.Message = "\"%s\" can't be a group's name: private, main, everyone, admins and shared stand for places and people wherever a space, its lists or its members are named. Choose another."
)

// The people named for a group (UsersNamed, MakeGroupOp).
const (
	MsgGroupNotUser said.Message = "\"%s\" is not a user of this wiki."
)

// What keeps a group from going (GroupKept).
const (
	msgGroupIncludedIn said.Message = "The group %s is made of %s among others: an admin takes it out of %s first, or removes it."
)

// A group's name that is taken (GroupTakenMsg).
const (
	msgGroupNameTaken said.Message = "There is a group called %s already. Choose another name."
)

// Writing a space's member list or title (SetSpaceMembers, SetSpaceTitle,
// ChangeSpaceFile).
const (
	MsgSpaceName     said.Message = "\"%s\" can't be a space's name: %s, and not private, main, everyone, admins or shared."
	MsgSpaceTitleBad said.Message = "A space's title is one line of at most 200 characters, with no hidden character that controls the text or turns its direction."
	// MsgSpaceNameTaken: a made space's file that is there already
	// (ShareHeldSpaceFiles; package spaces' making of a space).
	MsgSpaceNameTaken said.Message = "The name %s is taken: a space has it or had it, or pages were kept under it. Choose another."
)

// What a change in an ended space is refused with (WriteRefused), and
// bringing one back (RestoreSpaceOp), of one Make private ended in words
// that say nothing of the private space of its name, an admin being told
// them too; what one who reads a space alone is told when they try to
// change it (WriteRefused).
const (
	MsgSpaceReadsOnly    said.Message = "You can read %s but not change it: you read it alone. Ask one of its owners."
	msgSpaceArchived     said.Message = "%s is archived: nothing in it changes. Its owners unarchive it under Archived on Spaces."
	MsgSpaceEndedClosed  said.Message = "%s has ended: nothing in it changes. Restore the space first (its owners or an admin, under Ended on Spaces)."
	MsgSpaceEndedPrivate said.Message = "%s has ended: its owner closed it for good, so it can't be restored and nothing in it changes."
)

// What a clone of a space's history is told where the judge closes it
// (clonesStore), to one who is in the space: it ended.
const (
	msgCloneEnded said.Message = "this space is ended: its history can't be cloned"
)
