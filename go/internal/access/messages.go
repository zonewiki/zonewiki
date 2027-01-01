// Messages of the access layer: the texts its refusals and answers say,
// a part of the catalog (go/guards/messages_guard_test.go). Those the wiki says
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
	// Open to the doors: the words of a refusal.
	//
	//zone:door
	MsgReadOnly said.Message = "You can read this wiki but not change it: you are a viewer. Ask an admin of this wiki."
	// msgAccountGone: what who was disabled or removed is told, in the
	// request that was running.
	msgAccountGone said.Message = "Your account was disabled or removed, so you can't change anything. Ask an admin of this wiki."
	// MsgReadOnlyConnection: what an assistant is told when it tries to change
	// something through a connection that only reads.
	// Open to the doors: the words of a refusal.
	//
	//zone:door
	MsgReadOnlyConnection said.Message = "This connection only reads: whoever connected you chose that. Nothing was changed. " +
		"Tell them what you would have written; to let you write, they end this connection on Connect an assistant and connect you again."
	// msgNotThere: what who writes elsewhere is told of a place they aren't
	// in: the same for a person and for a connection that wasn't given it,
	// so it tells nothing of the place nor of what whoever connected it has.
	msgNotThere said.Message = "You can't write there. Nothing was changed. Ask an admin of this wiki, or whoever connected you."
	// MsgNoPrivate: what an asker that wasn't given the private pages
	// (LacksPrivate) is told when it would make or change something private.
	MsgNoPrivate said.Message = "This connection wasn't given your private pages, notes and tasks, so it can make none: " +
		"what it made there it couldn't see again. Use a shared page or a shared list (a task without a list goes to the private Inbox)."
	// MsgPrivateGoing: what a user is told there while their home's deletion
	// for good is certain and not finished (HomeGoing).
	MsgPrivateGoing said.Message = "Your personal space, with its pages, notes and Inbox, is being deleted for good: " +
		"nothing can be written there until that is done. Your other private spaces aren't part of it."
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

// A list or a task put into the main space by who isn't in it (MayPutAt).
const (
	msgNotInMain said.Message = "You aren't in the main space: its lists and tasks are its members', and you wouldn't see them"
)

// Making a list (CreateListOp).
const (
	MsgListNoPrivateSpace said.Message = "You have no private space called %s"
)

// A page that isn't there, or not one the user sees.
const (
	MsgNoPage said.Message = "No page %q"
)

// A place's folder of which a part can't be read (PlaceLeftRefused).
const (
	msgPlaceFolderUnread said.Message = "Nothing was deleted: what is in %s couldn't all be read, so it can't be deleted whole. Try again, or ask whoever runs this wiki to look at its folder."
)

// Changing a guide (ReadOnlyWhy): the wiki's, a space's.
const (
	// MsgGuide: what an editor is told when they try to change a guide.
	MsgGuide said.Message = "Only an admin of this wiki can change this page: it is a guide, which every user's assistant " +
		"follows. Ask an admin of this wiki."
	// msgGuideByToken: what an admin's assistant is told when it tries to
	// change the wiki's guide.
	msgGuideByToken said.Message = "An assistant can't change this page itself: it is the wiki's guide, which every user's assistant " +
		"follows. Nothing was changed. A change of its text by write_page, edit_page or append_to_page waits for an admin to confirm it; " +
		"for anything else an admin of this wiki changes it in the browser. The user is one: tell them what to change there."
	// MsgSpaceGuide: the same of a space's guide (the main space's folder
	// guides, a made space's), which only the space's owners change; its
	// title.
	MsgSpaceGuide said.Message = "Only an owner of the space %s can change this page: it is a guide, which the " +
		"assistant of everyone in the space follows. Ask one of its owners."
	// msgSpaceGuideByToken: msgGuideByToken of a space's guide, to an
	// owner's assistant; the space's title.
	msgSpaceGuideByToken said.Message = "An assistant can't change this page itself: it is a guide of the space %s, which the " +
		"assistant of everyone in the space follows. Nothing was changed. A change of its text by write_page, edit_page or append_to_page " +
		"waits for an owner of the space to confirm it; for anything else an owner changes it in the browser. The user is one: tell them what to change there."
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
// wiki's guide (its title, its list, its list with its verb), a list of more
// than eight entries, the list with its verb (one entry, several).
const (
	msgSpaceGuide   said.Message = "the wiki's guide, written by admins"
	msgGuideList    said.Message = "every user"
	msgGuideSees    said.Message = "every user reads"
	msgSpaceEntries said.Message = "%d entries"
	msgListSees     said.Message = "%s sees"
	msgListSee      said.Message = "%s see"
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
	// MsgSpaceTitleLock: a shared space's alone, a private one's may have it.
	MsgSpaceTitleLock said.Message = "A shared space's title can't contain a lock sign: a lock marks what only one person sees. Choose a title without it."
	// MsgSpaceNameTaken: a made space's file that is there already
	// (ShareHeldSpaceFiles; package spaces' making of a space).
	MsgSpaceNameTaken said.Message = "The name %s is taken: a space has it or had it, or pages were kept under it. Choose another."
)

// What a change in a closed space is refused with (WriteRefused);
// what one who reads a space alone is told when they try to change it
// (WriteRefused).
const (
	MsgSpaceReadsOnly   said.Message = "You can read %s but not change it: you read it alone. Ask one of its owners."
	msgSpaceArchived    said.Message = "%s is archived: nothing in it changes. Its owners unarchive it under Archived on Spaces."
	MsgSpaceEndedClosed said.Message = "%s is closed: nobody opens it, and nothing in it changes. Reopen it first, under Closed on Spaces."
)

// A change across spaces refused as a .gitignore names a file it would put
// (IgnoredSaid): the file, or that its user can't see it.
const (
	msgIgnoredNamed  said.Message = "Nothing was written: this change reaches two spaces kept apart, and a .gitignore names “%s”, a file it would write, so no version of it would be kept."
	msgIgnoredUnseen said.Message = "Nothing was written: this change reaches two spaces kept apart, and a .gitignore names a file it would write that you can't see, so no version of it would be kept."
)

// A change refused as git was told not to look at a file it would take away,
// write between spaces, or restore over (IgnoredSaid): the file, or that its
// user can't see it.
const (
	msgMarkedNamed  said.Message = "Nothing was changed: git was told not to look at “%s”, so no version would hold what this change writes to it or takes from it. Whoever keeps the wiki's files takes that mark off: git update-index --no-assume-unchanged FILE, or --no-skip-worktree FILE."
	msgMarkedUnseen said.Message = "Nothing was changed: git was told not to look at a file you can't see, so no version would hold what this change writes to it or takes from it. Ask whoever keeps the wiki's files."
)

// A change refused as git holds nothing of a file it would go over unseen
// (IgnoredSaid; store.MarkedError, Untracked): the file, or that its user
// can't see it.
const (
	msgUntrackedNamed  said.Message = "Nothing was changed: git keeps nothing of “%s” (a .gitignore names it, or it lies in a git repository of its own), so no version would hold what this change writes to it or takes from it."
	msgUntrackedUnseen said.Message = "Nothing was changed: git keeps nothing of a file you can't see (a .gitignore names it, or it lies in a git repository of its own), so no version would hold what this change writes to it or takes from it."
)
