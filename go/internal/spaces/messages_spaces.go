// Messages of spaces: the texts its refusals and answers say, a part of
// the catalog (go/internal/wiki/messages.go says how one is added;
// go/guards/messages_guard_test.go holds them): the spaces' files and operations
// (spaceops.go, spacename.go, spacemake.go, spacemembers.go,
// spacemembersask.go, spaceend.go, spaceprivate.go, spaceentries.go,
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

// Who a new wiki is for (whofor.go): what its first user, not signed in yet,
// is told where their answer can't be kept, and for the host why it can't.
const (
	msgWhoForGone message = "Your choice of who this wiki is for couldn't be kept, so you weren't added. " +
		"If the form doesn't ask for it again, sending it may set the wiki up without that choice, and everyone who uses the wiki may then be in its main space."
	msgWhoForNotWritten message = "Who this wiki is for couldn't be written down, so you weren't added. The server's log says why. " +
		"If the form doesn't ask for it again, sending it may set the wiki up without that choice, and everyone who uses the wiki may then be in its main space."
	msgWhoForNotKept  message = "Who this wiki is for can't be chosen: %s."
	msgWhoForNamed    message = "it has a user, or had one"
	msgWhoForNoAdmin  message = "this change gives it no admin"
	msgWhoForImported message = "it was imported"
	msgWhoForPublic   message = "ZONE_PUBLIC opens it to visitors"
	msgWhoForHolds    message = "its main space isn't new: %s is in it, or was changed"
	msgWhoForHasList  message = "%s is a list of its own"
	msgWhoForUnseen   message = "whether it is new can't be told (%s)"
)

// Writing a space's member list or title (SetSpaceMembers, SetSpaceTitle,
// ChangeSpaceFile).
const (
	msgSpaceName      = access.MsgSpaceName
	msgSpaceTitleBad  = access.MsgSpaceTitleBad
	msgSpaceTitleLock = access.MsgSpaceTitleLock
)

// Making a user or a group whose name a space's list may already hold
// (saveConfig: entriesStuck), or onto a settings file whose users and
// groups aren't known.
const (
	msgEntriesFileStuck   message = "%s may be named already in %s, which can't be changed (%s): mend that file by hand, or remove it, then try again."
	msgEntriesFolderStuck message = "%s may be named already in a space's member list in %s, which can't be listed (%s). Don't remove it: the lists of every space are there. Make it readable (a link: put back what it leads to), then try again."
	msgEntriesMoveStuck   message = "%s may be named already in a change of a space left unfinished in %s, which can't be read or changed (%s). Don't remove it: it may be all that says where a space's pages are. Mend it by hand or bring it back from a backup, then try again."
	msgEntriesRenameStuck message = "The group can't be renamed: the member lists get its new name first, and %s can't be taken out of %s or written there (%s). Mend that by hand, don't remove it (it says who is in a space), then try again."
	msgEntriesNotNow      message = "This can't be done now: a space's member list has to be mended by an admin first. Try again later."
	msgSettingsUnknown    message = "The settings file has an error (%s): mend it by hand first, then try again. Until then which users and groups a change makes can't be told, nor which entries naming them it has to take out of the spaces' member lists."
)

// Making a space and its member list (MakeSpaceOp, spacemake.go;
// CheckSpaceEntries and SpaceMembersOp, spacemembers.go).
const (
	msgSpaceNameTaken = access.MsgSpaceNameTaken
	// Why an emptied file can't be read (MsgSpaceFileBroken), where its
	// space's folder can't be told either (mendedByList).
	msgSpaceEmptiedFolderUnread message = "it is empty, and whether the folder %s is there can't be read"
	// A name place.ReservedSpaceNames keeps from new made spaces.
	msgSpaceNameReserved message = "\"%s\" can't be a space's name: Zonewiki keeps it for folders of its own."
	msgSpaceNoOne        message = "%s names no user or group of this wiki."
	// Why no member list is written while the settings file doesn't say who
	// is there, to an owner; the host and admins: msgSettingsUnknown.
	msgNamesNotNow       message = "This can't be done now: the wiki's settings file has to be mended by an admin first. Try again later."
	msgSpaceListChanged  message = "Nothing was written: the member list of %s was changed since you opened the form. Look at it as it is now and make your change again."
	msgSpaceNoEntries    message = "\"%s\" isn't an entry: a user's name, @group, everyone or admins, with :reads, :writes or :owns (everyone never owns)."
	msgSpaceListedOwners message = "Only the owners of %s mark it listed."
	msgSpaceListedMain   message = "The main space isn't listed: who is in it is what its member list says."
	msgSpaceListingOff   message = "An admin has turned listed spaces off: no space is shown to anyone who isn't in it."
	msgSpaceMainStays    message = "%s is the main space, which is never archived: the whole wiki works in it."
	msgSpaceOwnersOnly   message = "Only the owners of %s, and an admin, change who is in it, its title, archive it or close it."
	msgSpaceKeepsOwner   message = "A space keeps an owner: name another entry that owns it before you take the last one out or lower it."
	msgSpaceTakesFrom    message = "%s will no longer see %s: its pages, lists and history."
	msgSpaceShowsTo      message = "%s will see %s, its pages, lists and history, also what was written before."
	msgSpaceTakesShows   message = "%s will no longer see %s, and %s will see it, its history too."

	// The main space's, which say how many pages go dark for who loses it
	// (pagesSaid).
	msgMainTakesFrom  message = "%s will no longer see %s: its %s, lists and history."
	msgMainTakesShows message = "%s will no longer see %s and its %s, and %s will see it, its history too."

	// The main space's while nobody is in it, which say how many pages it
	// opens (pagesSaid), or that this can't be told, and on a public wiki
	// that everyone there is whoever isn't signed in too (mainOpenedSaid).
	msgMainOpens           message = "%s will see %s: its %s, lists and history, also what was written before."
	msgMainOpensUncounted  message = "%s will see %s: its pages, lists and history, also what was written before. How many pages it has can't be told just now."
	msgMainOpensPublic     message = "%s This wiki is public: anyone sees its pages without signing in."
	msgMainOpensPublicEdit message = "%s This wiki is public: anyone sees and changes its pages without signing in."

	// Who reads it but no longer changes it, and who changes it now who
	// only read it: said after who sees it and who no longer does.
	msgSpaceNoLongerWrites message = "%s will read %s but no longer change it."
	msgSpaceNowWrites      message = "%s will change %s, not only read it."

	// What the question ends with: what its button does (spaces.html).
	msgSpaceAskTakeOut message = "%s Click “Yes, do it” to take them out."
	msgSpaceAskLetIn   message = "%s Click “Yes, do it” to let them in."
	msgSpaceAskChange  message = "%s Click “Yes, do it” to make the change."

	// zonewiki space add and adopt while the spaces' files can't be listed.
	msgSpaceFilesUnread message = "%s, where every space's member list is, can't be listed, so which spaces there are can't be told. Don't remove it. Make it readable (a link: put back what it leads to), then try again."
)

// Leaving a space (LeaveSpaceOp).
const (
	msgSpaceLeaveNotNamed message = "You are in %s through a group, everyone or admins, not by your name: leave that, or ask its owners."
	msgSpaceLeaveLast     message = "You are the last owner of %s: name another owner under Manage… before you leave."
)

// A made space whose name has no folder ("spaces"): never closed or reopened, as no folder of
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
	// A change across spaces that touches it, or its deletion, left open: neither
	// closed nor reopened (unfinishedRefused).
	msgSpaceUnfinished message = "%s can't be closed, reopened or deleted now: a change across spaces that touches it is still being made. Try again in a moment."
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

// Deleting a closed space for good (DeleteSpaceOp).
const (
	msgHomeOf message = "The home of %s"
	// Its question: what goes and stays, a made space's name and what is kept
	// of it, in the SQLite store what other spaces' versions keep, the copy
	// from before the change of format where it is there, a removed user's,
	// and the word to type.
	msgSpaceDeleteAsk     message = "Delete %s for good? Its pages, files, tasks and their whole history are erased. This can't be undone, not even by an admin. What stays: backups of the server, exports and clones made before; mentions of it in other spaces; pages and tasks moved out of it. Pages and tasks elsewhere that show a file kept in it lose that file. Pages and tasks moved into it from another space keep their older versions in that space's history, and the files those pages show stay there too."
	msgSpaceDeleteMade    message = "%s Its name stays taken. The name and the log of who was in it stay on the server, where only admins can look."
	msgSpaceDeleteShared  message = "%s A change made at once in it and in another space stays in the other's history, but says only \"Change files\" from then on."
	msgSpaceDeleteArchive message = "%s The copy of the wiki from before its change of format may still hold its older history; whoever runs the server can delete that copy."
	msgSpaceDeleteRemoved message = "%s Until you delete it, a user added again under the name %s gets it back."
	msgSpaceDeleteType    message = "%s Type %s to delete it."
	msgSpaceDeleteTyped   message = "Nothing was deleted: to delete %s for good, type %s."
	// Not deleted, and nothing changed: its repository is being packed, a cause the log says, and one whose
	// intent may not be gone for good.
	msgSpaceDeletePacked       message = "%s isn't deleted, and nothing changed: its history is being packed. Try again later."
	msgSpaceNotDeleted         message = "%s isn't deleted, and nothing changed. The server log says why: ask whoever runs this wiki to look at it."
	msgSpaceNotDeletedUnsynced message = "%s isn't deleted, and nothing changed. But taking its deletion back failed, and Zonewiki's next start may still delete it: ask whoever runs this wiki to look at the server log."
	// Certain to go, but stopped; gone, and gone with a rest left.
	msgSpaceDeleteWaits message = "%s is being deleted for good, which can't be undone, but a step failed: the server log says which. Zonewiki goes on with it at its next start."
	msgSpaceDeleted     message = "%s is deleted for good."
	msgSpaceDeletedRest message = "%s is deleted for good. Clearing away the rest of it failed: the server log says why, and Zonewiki goes on with it at its next start."
)

// Closing or reopening a space: what its task folder holds, read
// strictly (OwnerHolds).
const (
	msgSpaceTasksUnreadable message = "Nothing was done to %s: %s can't be read, so what it holds isn't known. Fix it or bring it back from its history first."
)

// What a change in an ended space is refused with (WriteRefused), and
// bringing one back (RestoreSpaceOp); what one who reads a space alone is
// told when they try to change it (WriteRefused).
const (
	msgSpaceEndedClosed                = access.MsgSpaceEndedClosed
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

// A private space made, closed and reopened (MakePrivateSpaceOp,
// EndSpaceOp, RestoreSpaceOp).
const (
	msgPrivateSpaceIndex message = "\"index\" can't be a private space's name: it is the name of its home page."
	msgPrivateSpaceHome  message = "\"home\" can't be a private space's name: it is the name of your personal space."
	msgPrivateSpaceHave  message = "You have a private space %s."
	// One of the name they closed, and something at its place that no space
	// keeps (privateKeyClaimed).
	msgPrivateSpaceClosed message = "You closed a private space %s. Reopen it or delete it for good under Closed, or choose another name."
	msgPrivatePlaceTaken  message = "The name %s is taken: something lies at %s that belongs to no space. Choose another name, or ask whoever runs this wiki to look at it."
	// Closing one, and reopening it: asked of its user, or of an admin,
	// who is told its name and whose it is, nothing else.
	msgPrivateSpaceEndAsk        message = "Close your private space %s? Everything in it is kept, but nobody can open it, you included, until it is reopened. You can reopen it under Closed, or delete it for good there. An admin sees its name and that it is yours, never what is in it, and can reopen it for you or delete it for good."
	msgPrivateSpaceRestoreAsk    message = "Reopen your private space %s? Only you will see it, with everything in it as it was."
	msgPrivateSpaceRestoreForAsk message = "Reopen the private space %s of %s? Only %s will see it."
	msgPrivateSpaceOf            message = "The private space %s of %s"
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

// Changing a group by a form opened when it was another, or other than it is
// (stillShown), and a user's groups by one opened when they were others
// (UserGroupsOp).
const (
	msgGroupChanged      message = "Nothing was changed: the group %s isn't as it was when you opened the form, or is another group by now. Look at it as it is now and make your change again."
	msgUserGroupsChanged message = "Nothing was changed: the groups of %s aren't those they were in when you opened the form. Look at them as they are now and make your change again."
)

// Making a group of groups (GroupIncludesOp).
const (
	msgGroupExists message = "There is a group %s already. What it includes is under its Manage…."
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
