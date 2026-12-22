// Messages of spaces: the texts its refusals and answers say, a part of
// the catalog (go/internal/wiki/messages.go says how one is added;
// go/messages_guard_test.go holds them): the spaces' files and operations
// (spaceops.go, spaceend.go, spaceprivate.go, spaceentries.go,
// settingsedit.go), the pages counted (spacemoves.go), groups
// (groupops.go) and signing up (signup.go). This file names the types
// message and said (of internal/said).

package spaces

import (
	"zonewiki/internal/access"
	saidpkg "zonewiki/internal/said"
)

// message: a text of the catalog, a format its values are put into
// (said.Message).
type message = saidpkg.Message

// said: a text of the catalog with its values, made by with
// (msgSpaceName.With(name)) and told by String() (said.Said).
type said = saidpkg.Said

// Writing a space's member list or title (SetSpaceMembers, SetSpaceTitle,
// ChangeSpaceFile).
const (
	msgSpaceName     = access.MsgSpaceName
	msgSpaceTitleBad = access.MsgSpaceTitleBad
)

// Making a user or a group whose name a space's list may already hold
// (saveConfig: entriesStuck), or onto a settings file whose users and
// groups aren't known.
const (
	msgEntriesFileStuck   message = "%s may be named already in %s, which can't be changed (%s): mend that file by hand, or remove it, then try again."
	msgEntriesFolderStuck message = "%s may be named already in a space's member list in %s, which can't be listed (%s). Don't remove it: the lists of every space are there. Make it readable (a link: put back what it leads to), then try again."
	msgEntriesMoveStuck   message = "%s may be named already in a Share… left unfinished in %s, which can't be read or changed (%s). Don't remove it: it may be all that says where a space's pages are. Mend it by hand or bring it back from a backup, then try again."
	msgEntriesNotNow      message = "This can't be done now: a space's member list has to be mended by an admin first. Try again later."
	msgSettingsUnknown    message = "The settings file has an error (%s): mend it by hand first, then try again. Until then which users and groups a change makes can't be told, nor which entries naming them it has to take out of the spaces' member lists."
)

// msgSpaceMoveUntold: Only me or Remove of a private space, where an earlier change's intent can't be read or a move of pages out of
// there finishes at the next start (spaceMoveNaming).
const msgSpaceMoveUntold message = "Nothing was changed: an earlier move isn't finished here, or whether it is can't be told. Do it again after Zonewiki's next start; if that doesn't help, an admin finds why in the server's log."

// Making a space and its member list (spaceops.go: MakeSpaceOp,
// CheckSpaceEntries, SpaceMembersOp).
const (
	msgSpaceNameTaken = access.MsgSpaceNameTaken
	// A name place.ReservedSpaceNames keeps from new made spaces.
	msgSpaceNameReserved message = "\"%s\" can't be a space's name: Zonewiki keeps it for folders of its own."
	msgSpaceNoOne        message = "%s names no user or group of this wiki."
	msgSpaceNoEntries    message = "\"%s\" isn't an entry: a user's name, @group, everyone or admins, with :reads, :writes or :owns (everyone never owns)."
	msgSpaceListedOwners message = "Only the owners of %s mark it listed."
	msgSpaceListedMain   message = "The main space isn't listed: who is in it is what its member list says."
	msgSpaceListingOff   message = "An admin has turned listed spaces off: no space is shown to anyone who isn't in it."
	msgSpaceMainStays    message = "%s is the main space, which is never archived: the whole wiki works in it."
	msgSpaceOwnersOnly   message = "Only the owners of %s, and an admin, change who is in it, its title, archive it or remove it."
	msgSpaceKeepsOwner   message = "A space keeps an owner: name another entry that owns it before you take the last one out or lower it."
	msgSpaceTakesFrom    message = "%s will no longer see %s: its pages, lists and history."
	msgSpaceShowsTo      message = "%s will see %s, its pages, lists and history, also what was written before."
	msgSpaceTakesShows   message = "%s will no longer see %s, and %s will see it, its history too."

	// The main space's, which say how many pages go dark for who loses it
	// (pagesSaid), and how many more the wiki's guide pulls in, which every
	// user reads.
	msgMainTakesFrom       message = "%s will no longer see %s: its %s, lists and history."
	msgMainTakesShows      message = "%s will no longer see %s and its %s, and %s will see it, its history too."
	msgMainTakesFromGuide  message = "%s will no longer see %s: its %s, lists and history. The wiki's guide pulls in %d more of its pages, which every user still reads."
	msgMainTakesShowsGuide message = "%s will no longer see %s and its %s, and %s will see it, its history too. The wiki's guide pulls in %d more of its pages, which every user still reads."

	// Who reads it but no longer changes it, and who changes it now who
	// only read it: said after who sees it and who no longer does.
	msgSpaceNoLongerWrites message = "%s will read %s but no longer change it."
	msgSpaceNowWrites      message = "%s will change %s, not only read it."

	// What the question ends with: what saving again does.
	msgSpaceAskTakeOut message = "%s Save again to take them out."
	msgSpaceAskLetIn   message = "%s Save again to let them in."
	msgSpaceAskChange  message = "%s Save again to make the change."

	// zonewiki space add and adopt while the spaces' files can't be listed.
	msgSpaceFilesUnread message = "%s, where every space's member list is, can't be listed, so which spaces there are can't be told. Don't remove it. Make it readable (a link: put back what it leads to), then try again."

	// zonewiki space add --existing-folder (MakeSpaceOnHost).
	msgSpaceNoFolderToTake message = "There is no folder %s to make the space on."
	msgSpaceFolderHoldsGit message = "%s holds a git repository Zonewiki didn't make: zonewiki space adopt %s makes it the space, its history kept."
)

// Leaving a space (LeaveSpaceOp).
const (
	msgSpaceLeaveNotNamed message = "You are in %s through a group, everyone or admins, not by your name: leave that, or ask its owners."
	msgSpaceLeaveLast     message = "You are the last owner of %s: name another owner under Manage… before you leave."
)

// A made space whose name has no folder under the layout (spaces under
// SpaceStores): never closed or reopened, as no folder of
// its is there to read (endOf, restoreAsk).
const msgSpaceNoFolder message = "The space %s has no folder in this wiki, so this can't be done to it: ask an admin."

// Closing a space (EndSpaceOp).
const (
	msgSpaceMainEnds message = "The main space can't be closed."
	// What lies at its folder can't be told, or no store keeps it (planClose).
	msgSpaceCloseUnread message = "The space isn't closed: what is in %s couldn't all be read. Try again, or ask whoever runs this wiki to look at its folder."
	// Close's question: who loses sight of it, its lists, and Archive… for
	// who would keep it readable (not of one archived already).
	msgSpaceEndAsk         message = "Close %s? Everything in it is kept, but nobody can open it, its members included, until an owner or an admin reopens it. Who loses sight of it: %s. To keep it readable for its members, archive it instead."
	msgSpaceEndArchivedAsk message = "Close %s? Everything in it is kept, but nobody can open it, its members included, until an owner or an admin reopens it. Who loses sight of it: %s."
	msgSpaceEndLists       message = "%s Nobody sees its %s until it is reopened."
	// A move into or out of the space, or its deletion, left open: neither
	// closed nor reopened (unfinishedRefused).
	msgSpaceUnfinished message = "%s can't be closed or reopened now: a move into or out of it is left unfinished. Zonewiki goes on with it at its next start; an admin sees it on the Admin page."
	// The same where a part of the move is left, which no start lands.
	msgSpaceMoveLeft message = "%s can't be closed or reopened now: a move of pages into or out of it is left half done, and Zonewiki doesn't finish it by itself. An admin sees on the Admin page what is left of it and what to do."
	// A space's task lists, named (to who is in it) or counted (to an admin
	// who isn't), and their open tasks (listsSaid).
	msgTaskListsNamed   message = "task lists %s (%s)"
	msgTaskListsCounted message = "task lists (%s, %s)"
	// Its tasks in no list (or in a list neither its registry nor lists/
	// has), counted, beside its lists or alone (listsSaid).
	msgTasksInNoList            message = "%s in no list"
	msgTasksInNoListOpen        message = "%s (%s)"
	msgTaskListsAndLooseNamed   message = "task lists %s and %s (%s)"
	msgTaskListsAndLooseCounted message = "task lists (%s and %s, %s)"
)

// Closing or reopening a space: what its task folder holds, read
// strictly (OwnerHolds).
const (
	msgSpaceTasksUnreadable message = "Nothing was done to %s: %s can't be read, so what it holds isn't known. Fix it or bring it back from its history first."
	msgPrivatePagesUnlisted message = "Nothing was done to %s: not all of its pages can be read, so what they show isn't known. Fix them or bring them back from their history first."
)

// What a change in an ended space is refused with (WriteRefused), and
// bringing one back (RestoreSpaceOp), of one Make private ended in words
// that say nothing of the private space of its name, an admin being told
// them too; what one who reads a space alone is told when they try to
// change it (WriteRefused).
const (
	msgSpaceEndedClosed                = access.MsgSpaceEndedClosed
	msgSpaceEndedPrivate               = access.MsgSpaceEndedPrivate
	msgSpaceRestoreAsk         message = "Reopen %s? %s will see it again, with everything in it. Assistants limited to it before don't get it back: change their connections."
	msgSpaceRestoreArchivedAsk message = "Reopen %s? %s will see it again, with everything in it, archived as before: nothing in it changes until its owners unarchive it. Assistants limited to it before don't get it back: change their connections."
	// Its lists and tasks, one task alone apart; one without pages, which
	// a version that deleted them on ending may have left so; one whose
	// pages can't be listed, so that isn't known.
	msgSpaceRestoreLists    message = "%s Its %s come back as they were."
	msgSpaceRestoreTask     message = "%s Its %s comes back as it was."
	msgSpaceRestoreUnlisted message = "%s Its pages couldn't all be listed: ask whoever runs this wiki to look at its folder."
	msgSpaceRestoreNoPages  message = "%s It holds no pages: if an older version of Zonewiki deleted them when the space ended, they are in its Deleted Pages, to restore from there."
)

// A private space made, renamed and removed (spaceprivate.go:
// MakePrivateSpaceOp, RemovePrivateSpaceOp).
const (
	msgPrivateSpaceIndex message = "\"index\" can't be a private space's name: it is the name of its home page."
	msgPrivateSpaceHome  message = "\"home\" can't be a private space's name: it is the name of your personal space."
	msgPrivateSpaceHave  message = "You have a private space %s."
	msgPrivateSpaceAsk   message = "%s will be a folder of Private again; its pages stay."
	// The question (%s) with what closes with the space (its task lists,
	// listsSaid, or its tasks in none), and its name to make it again.
	msgPrivateSpaceListsClose message = "%s Its %s close with it: no one sees them while it is removed, and they stay in its folder. Make the space %s again under Make a space with Only me to bring them back as they were."
	msgPrivateSpaceTaskCloses message = "%s Its %s closes with it: no one sees it while it is removed, and it stays in its folder. Make the space %s again under Make a space with Only me to bring it back as it was."
)

// Move to space… of a page whose copies can't be worked out (shareTarget)
// for a cause that is no refusal: the dialog says so for that space.
const (
	msgShareCopiesUnknown message = "The files it shows can't be looked at to be copied there (Zonewiki's log says why)"
)

// How many pages (pagesSaid): one, more or none.
const (
	msgOnePage    message = "1 page"
	msgPagesCount message = "%d pages"
	// msgPagesUncounted: in their place where they couldn't be listed.
	msgPagesUncounted message = "pages"
)

// Changing who is in a group (GroupPeopleOp).
const (
	msgGroupKeepsOwner message = "A group keeps an owner: name who takes it over before you take yourself out."
)

// Renaming a group (RenameGroupOp).
const (
	msgGroupAlreadyCalled message = "The group is called %s already."
)

// Signing up with a welcome link (UseSignup, signup.go).
const (
	msgSignupNameInvalid  message = "Use lowercase letters, digits and hyphens for your user name (e.g. alice, mary-ann)."
	msgSignupNameTaken    message = "The user name %s is taken: choose another."
	msgSignupAddressTaken message = "There is an account with your address already: sign in with it."
)
