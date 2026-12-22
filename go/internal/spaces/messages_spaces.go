// Messages of spaces: the texts its refusals and answers say, a part of
// the catalog (go/internal/wiki/messages.go says how one is added;
// go/messages_guard_test.go holds them): the spaces' files and operations
// (spaceops.go, spaceend.go, spaceprivate.go, spaceshare.go,
// spacemakeprivate.go, spaceentries.go, settingsedit.go), the pages counted
// (spacemoves.go), a place's folder moved (spacefolders.go), groups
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

// msgSpaceMoveUntold: Share…, Make private or Remove of a private space,
// where an earlier change's intent can't be read or a move of pages out of
// there finishes at the next start (spaceMoveNaming).
const msgSpaceMoveUntold message = "Nothing was changed: an earlier move isn't finished here, or whether it is can't be told. Do it again after Zonewiki's next start; if that doesn't help, an admin finds why in the server's log."

// Making a space and its member list (spaceops.go: MakeSpaceOp,
// CheckSpaceEntries, SpaceMembersOp).
const (
	msgSpaceNameTaken = access.MsgSpaceNameTaken
	// A name place.ReservedSpaceNames keeps from new made spaces.
	msgSpaceNameReserved message = "\"%s\" can't be a space's name: Zonewiki keeps it for folders of its own."
	msgSpaceNoOne        message = "%s names no user or group of this wiki."
	msgShareGuide        message = "Nothing was shared: %s is a guide, which every member's assistant would follow there: move or delete it first"
	// Share…'s task lists (shareTasks, shareAsk, shareEnd): a list folder
	// its registry doesn't name (made by hand); the question (%s) with the
	// lists that go along; what is left once the pages moved.
	msgShareListFolder message = "Nothing was shared: %s has a list folder %s that no list of it names. Move or delete the folder first."
	// Share… under SpaceStores (shareAsk): the space's history goes along
	// with its folder, and the sharer's connections kept from their
	// private pages (no_private, every space) see it from then on.
	msgShareHistoryGoes     message = "%s Its files, earlier versions and Deleted Pages go along: they will see those too."
	msgShareFilesGo         message = "%s Its files go along, also those no page shows: they will see those too."
	msgShareConnectionsGain message = "%s Your connections %s, kept from your private pages, will see it too."
	msgShareListsGo         message = "%s The task lists %s of %s go along: %s, each with its comments and history."
	msgShareListsLeft       message = "The pages are in %s, but %s still holds %s, yours alone as before: make each list shared with %s (a list's ⋯ menu), then remove %s on Spaces."
	// A space's list's move that stopped (%s: what is left) with why (%s),
	// and a list whose tasks changed since the yes (Share…, Make private:
	// carryList, shareEnd, endMadePrivate).
	msgStoppedWhy          message = "%s Why it stopped: %s"
	msgListChangedSinceYes message = "#%s has changed since you said yes"
	// The move of Share…, Make private or End would write other links as their
	// words than its question listed (movePlainYes).
	msgMoveLinksPlainChanged message = "Nothing was moved: links on the pages would become plain text that the question didn't list. Ask again."
	msgSpaceNoEntries        message = "\"%s\" isn't an entry: a user's name, @group, everyone or admins, with :reads, :writes or :owns (everyone never owns)."
	msgSpaceListedOwners     message = "Only the owners of %s mark it listed."
	msgSpaceListedMain       message = "The main space isn't listed: who is in it is what its member list says."
	msgSpaceListingOff       message = "An admin has turned listed spaces off: no space is shown to anyone who isn't in it."
	msgSpaceMainStays        message = "%s is the main space, which is never archived: the whole wiki works in it."
	msgSpaceOwnersOnly       message = "Only the owners of %s, and an admin, change who is in it, its title, archive it or remove it."
	msgSpaceKeepsOwner       message = "A space keeps an owner: name another entry that owns it before you take the last one out or lower it."
	msgSpaceTakesFrom        message = "%s will no longer see %s: its pages, lists and history."
	msgSpaceShowsTo          message = "%s will see %s, its pages, lists and history, also what was written before."
	msgSpaceTakesShows       message = "%s will no longer see %s, and %s will see it, its history too."

	// Share…'s private space said where its title is the made space's (in
	// msgShareListsLeft, msgShareTasksUnreadable), and its task folder that
	// can't be read once the pages moved.
	msgSharePrivateSame     message = "the private space of that name"
	msgShareTasksUnreadable message = "The pages are in %s, but %s can't be read, so what %s still holds isn't known. Fix it or bring it back from its history, then make each list left shared with %s (a list's ⋯ menu) and remove %s on Spaces."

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
// SpaceStores): never made private, ended or restored, as no folder of
// its is there to read (planMakePrivate, planSpaceEnd, restoreAsk).
const msgSpaceNoFolder message = "The space %s has no folder in this wiki, so this can't be done to it: ask an admin."

// Ending a space (EndSpaceOp).
const (
	msgSpaceMainEnds message = "The main space can't be removed."
	msgSpaceEndHow   message = "Say what becomes of its pages: move them to another space you write in, or delete them."
	// What else a space's folder holds that the wiki's history doesn't keep as it is,
	// which an end or Make private would lose (endUnkeptRefused): to an
	// admin, who is to move them on the server, and to anyone else, who
	// asks an admin. The same once Make private's pages moved
	// (makePrivateUnkept): the folder they are in, the space's.
	msgSpaceEndUnkept         message = "Nothing was changed: %s/ holds files that aren't pages and aren't kept in the history, which this would delete. Ask an admin to move or remove them on the server (its log names them), then try again."
	msgSpaceEndUnkeptAdmin    message = "Nothing was changed: %s/ holds files that aren't pages and aren't kept in the history, which this would delete. The server's log names them: move or remove them on the server, then try again."
	msgMakePrivateUnkept      message = "Its pages are in %s, but %s/ holds files that aren't pages and aren't kept in the history, so the space isn't removed. Ask an admin to move or remove them on the server (its log names them); then Make private again finishes it."
	msgMakePrivateUnkeptAdmin message = "Its pages are in %s, but %s/ holds files that aren't pages and aren't kept in the history, so the space isn't removed. The server's log names them: move or remove them on the server, and Make private again finishes it."
	msgSpaceEndOutside        message = "An admin who isn't in a space removes it only by deleting its pages: moving them is for who writes in both spaces."
	msgSpaceEndNoTarget       message = "You don't write in a space called %s: choose one of yours."
	msgSpaceEndEmptyAsk       message = "Remove %s? It holds nothing. Its name stays taken."
	// A space with task lists and no pages, and one whose uploads stay
	// closed with it (UploadsKept), with or without lists (endQuestion).
	msgSpaceEndNoPagesAsk message = "Remove %s? It holds no pages. Its name stays taken."
	msgSpaceEndFilesAsk   message = "Remove %s? It holds no pages; its files stay closed with it: no one opens them while it is removed, and Restore brings them back. Its name stays taken."
	msgSpaceEndDeleteAsk  message = "Remove %s and delete its %s? Who loses them: %s. The space is kept, closed: its members still read its history and Deleted Pages, nothing in it changes, and its name stays taken."
	msgSpaceEndMoveAsk    message = "Remove %s and move its %s to %s/ in %s, where %s them and the folder's name? Its name stays taken."
	msgSpaceEndNoFolder   message = "Say the folder its pages go into. Who is in the space they go to sees its name."
	// The question (%s) of a delete or move where its uploads stay closed
	// with it (UploadsKept): a moved page's files go along as copies.
	msgSpaceEndFilesStay message = "%s Its files stay closed with it: no one opens them while it is removed, and Restore brings them back."
	// The question (%s) as one alone in the space is asked it (endAsk): the
	// space is kept, so its pages' past is too.
	msgSpaceEndAlone            message = "%s You alone are in it, but an admin can restore it later and add members, who then read its pages' past."
	msgSpaceEndAloneMakePrivate message = "%s You alone are in it, but an admin can restore it later and add members, who then read its pages' past: to take its pages along for good, choose Make private instead."
	// The same where its uploads stay closed with it too (UploadsKept):
	// Make private takes them along with its pages.
	msgSpaceEndAloneFiles            message = "%s You alone are in it, but an admin can restore it later and add members, who then read its pages' past and open its files."
	msgSpaceEndAloneFilesMakePrivate message = "%s You alone are in it, but an admin can restore it later and add members, who then read its pages' past and open its files: to close it for good instead, choose Make private, which takes its pages and files along."
	// The question (%s) with the task lists that close with the space
	// (listsSaid).
	msgSpaceEndListsClose message = "%s Its %s close with it: no one sees them while it is removed, and Restore brings them back as they were."
	// The same of one task in no list alone (OneLoose).
	msgSpaceEndTaskCloses message = "%s Its %s closes with it: no one sees it while it is removed, and Restore brings it back as it was."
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

// Ending a space or making it private: what its task folder holds, read
// strictly (OwnerHolds).
const (
	msgSpaceHasTasks        message = "%s has %s in no list. Move or delete them first."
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
	msgSpaceRestoreOwners      message = "Only the owners of %s, and an admin, restore it."
	msgSpaceRestoreAsk         message = "Restore %s? %s will see it again and write in it as before. Its pages stay in its Deleted Pages, to restore from there, and connections given only some spaces don't get it back."
	msgSpaceRestoreArchivedAsk message = "Restore %s? %s will see it again, archived as before: nothing in it changes until its owners unarchive it. Its pages stay in its Deleted Pages, to restore from there, and connections given only some spaces don't get it back."
	// The question (%s) with the task lists that come back (listsSaid).
	msgSpaceRestoreLists message = "%s Its %s come back as they were."
	msgSpaceRestoreTask  message = "%s Its %s comes back as it was."
	// The question (%s) of one whose uploads come back (UploadsKept).
	msgSpaceRestoreFiles message = "%s Its files come back with it."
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

// A made space made private (spacemakeprivate.go: MakePrivateOp).
const (
	msgMakePrivateMain        message = "The main space can't be made private."
	msgMakePrivateNotAlone    message = "%s can be made private only while you alone are in it, named in its member list as its owner, not through a group, everyone or admins: first change its Members to %s:owns alone."
	msgMakePrivateSpaceThere  message = "You have a private space %s already, and %s would become one of that name: remove that one under Only you, and rename or move its folder in your Private, first."
	msgMakePrivateFolderThere message = "There is a folder %s in your Private already: rename or move it first."
	// What is in the way there is no space's, so its user neither sees nor
	// moves it: the host's to move, or, where the store holds its pages
	// (SQLite), made a space of theirs first.
	msgMakePrivatePlaceNoSpaces  message = "What lies at %s on the server belongs to no space or can't be read, so you can't move it here: whoever runs the server has to move it first."
	msgMakePrivateFolderNoSpaces message = "There is a folder %s that belongs to no space, so no one sees its pages: make it your private space with Only me under Make a space first, then you can move them."
	// Who can take the made space's name after Make private: its user
	// alone, by Share… of the private space (shareTakesBack), or no one.
	msgMakePrivateNameHers message = "no one else can take its name"
	msgMakePrivateNameGone message = "no one can take its name again, not even you"
	msgMakePrivateAsk      message = "Make %s private? Its %s move to %s, where you alone see them, as now. The space is removed for good, never to be restored: its history stays with you alone, and %s."
	msgMakePrivateNotEnded message = "Its pages are in %s, a folder of Private, but the space isn't removed: Make private again finishes it."
	msgMakePrivateNoFile   message = "Its pages are in %s and the space is removed, but the private space isn't made: make it with Only me and the name %s"
	// Its task lists (makePrivateTasks, endMadePrivate): the question (%s)
	// with the lists that go along; a list folder its registry doesn't
	// name (Share…'s words beside: msgShareListFolder); what a removed
	// private space of the name keeps in its folder; what is left once the pages moved
	// (with msgStoppedWhy); a task folder that can't be read then; the
	// private space made but the made space not removed.
	msgMakePrivateListsGo         message = "%s Its task lists %s go along: %s, each with its comments and history. No one is assigned to them or follows them there."
	msgMakePrivateListFolder      message = "Nothing was made private: %s has a list folder %s that no list of it names. Move or delete the folder first."
	msgMakePrivateListsKept       message = "Nothing was made private: your Private still has the task lists of a private space %s you removed, kept in its folder. Make the space %s again under Make a space with Only me to bring them back, move the pages of the space you are making private into it, then choose Make private again, which takes its task lists along."
	msgMakePrivateListsLeft       message = "Its pages are in %s, but %s still holds %s, yours alone as before, so it isn't removed: Make private again finishes it."
	msgMakePrivateTasksUnreadable message = "Its pages are in %s, but %s can't be read, so what %s still holds isn't known, and it isn't removed. Fix it or bring it back from its history, and Make private again finishes it."
	msgMakePrivateEmptyNotEnded   message = "Its pages and task lists are in your private space %s, but the space %s isn't removed: Make private again finishes it."
	// Make private again (makePrivateAgain): the question where the space
	// holds no pages and its folder (with no file: it becomes the private
	// space) or the private space of its name is in Private already, with
	// the lists that go into it and the end; a list of one name on both
	// sides, a list folder there that no list of it names.
	msgMakePrivateAgainFolder     message = "Make %s private? It holds no pages, and %s is in your Private already, where you alone see it: it becomes your private space %s."
	msgMakePrivateAgainSpace      message = "Make %s private? It holds no pages, and your private space %s is in your Private already, where you alone see it."
	msgMakePrivateAgainLists      message = "%s Its task lists %s go into it: %s, each with its comments and history. No one is assigned to them or follows them there."
	msgMakePrivateAgainEnd        message = "%s The space is removed for good, never to be restored: its history stays with you alone, and %s."
	msgMakePrivateListOnBoth      message = "Nothing more was made private: your private space %s has a list %s, and so has the space. Rename one of them, and Make private again finishes it."
	msgMakePrivateListFolderThere message = "Nothing more was made private: your private space %s has a list folder %s that no list of it names. Move or delete the folder, and Make private again finishes it."
	// The folder there with no file whose pages name her personal lists by
	// plain names (makePrivateResumeHers): its pages are maybe hers.
	msgMakePrivateResumeHers message = "Nothing was made private: pages in %s name your own task lists %s by their plain names, which in a private space name its own lists. Write each as private/ and its name on those pages (private/%s), or first make %s a private space with Only me under Make a space, which keeps them pointing at your lists; then Make private again carries the space's lists into it."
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
)

// Moving a place's folder into another place (moveFolderInto).
const (
	msgShareFolderExists        message = "There is a folder %q in the wiki already: give the pages' folder another name."
	msgShareFolderLeft          message = "The pages moved, but nothing else of %s was deleted"
	msgSpaceEndCopyLeft         message = "The pages moved, except the old copy at %s, kept as it changed meanwhile, so the space was not ended: check it and remove it, then end the space again.%s"
	msgSpaceEndCopyNotWhole     message = "The pages moved, except the old copy at %s, kept as a write beside the new copy failed, so the old one may be the only copy of a file and the space was not ended: check that the new copy has everything, its uploads too, before you remove the old one, or ask an admin, then end the space again.%s"
	msgSpaceEndCopyPending      message = "The pages moved, but their old copies at %s are taken away at Zonewiki's next start, so the space was not ended: end it again after that start.%s"
	msgSpaceEndCopyUnknown      message = "The pages moved, but whether their old copies at %s are taken away can't be told, so the space was not ended: end it again after Zonewiki's next start.%s"
	msgSpaceEndCopyNotCommitted message = " The pages in %s are written but not committed yet: Uncommitted lists them."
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
