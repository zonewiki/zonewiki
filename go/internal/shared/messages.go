// Messages of what content's pages and tasks both rest on: the texts its
// refusals and answers say, a part of the catalog
// (go/internal/wiki/messages.go says how one is added;
// go/guards/messages_guard_test.go holds them). The texts the wiki or content says
// too are exported, and they name them shared.MsgX. This file names the
// types message and said (of internal/said) and has the texts more than
// one of content's areas uses.

package shared

import saidpkg "zonewiki/internal/said"

// message: a text of the catalog, a format its values are put into
// (said.Message).
type message = saidpkg.Message

// said: a text of the catalog with its values, made by with
// (msgNoPage.With(slug)) and told by String() (said.Said).
type said = saidpkg.Said

// A list named that isn't there: a task put in it (applyList,
// importTargetOf), a list to change (listForWrite, PinListOp,
// FollowListOp).
const (
	// MsgNoList: a list named that isn't there, or that its asker doesn't see.
	// Open to tasks, which says it.
	//
	//zone:door tasks
	MsgNoList message = "No list #%s"
)

// The task a file is uploaded for (TaskUploadPlace): none its sender sees;
// more than one of the id, or one and what can't be read; none among what
// can be read.
const (
	msgUploadNoTask      message = "No such task"
	msgUploadWhichTask   message = "There is, or may be, more than one task of this id, each in a space of its own, so nothing was uploaded. Name the one the file is for: %s."
	msgUploadTasksUnread message = "Some of your tasks can't be read now, so whether one has this id can't be told: nothing was uploaded. Try again later."
)

// A list op's registries refused at their landing and dropped, beside
// what else it saved: another place's pins (LandApart), a rename's
// pages and task files (ApplyListRename).
const (
	// MsgListsNotSaved: a list's op whose registry couldn't be written. Open to
	// tasks, which says it.
	//
	//zone:door tasks
	MsgListsNotSaved message = "the change of the lists is not saved"
	// MsgListsMadeInPart: a list's op made, what follows it in another
	// space (a pin, a page's or a task's address) not saved there.
	// Open to tasks' tests, which compare it.
	//
	//zone:door tasks_test
	MsgListsMadeInPart message = "the change is made, but what follows it in another space is not saved there"
)

// Names in a row, the last after "and" (NamesAnd), and people too many to
// name (people): the names before the last, the last; how many.
const (
	// MsgPeopleCount: how many people, in a move's question. Open to spaces,
	// whose questions say it.
	//
	//zone:door spaces
	MsgPeopleCount message = "%d people"
)

// Renaming what pages name, a tag (CheckTagRename) or a list (ScanPages),
// when a page can't be read or the pages can't be listed.
const (
	// MsgRenamePageUnreadable: a rename refused, a page it might change not
	// read. Open to content and tasks, whose renames say it.
	//
	//zone:door content tasks
	MsgRenamePageUnreadable message = "Nothing was renamed: a page can't be read (Zonewiki's log says which)"
	// MsgRenamePagesUnlisted: a rename refused, the pages it might change not
	// listed. Open to content and tasks, whose renames say it.
	//
	//zone:door content tasks
	MsgRenamePagesUnlisted message = "Nothing was renamed: the pages can't be listed (Zonewiki's log says why)"
)

// msgSharesNotChanged: a deletion or a move refused, as the share links to
// what goes couldn't be taken off it first (liftShares).
const msgSharesNotChanged message = "Nothing was changed: the share links in .zone/share-links can't be changed. Ask an admin of this wiki: Zonewiki's log says why, and what mends it."

// Moving pages to another space, asked first (MoveQuestion): what moves
// (one page: tasklogic.MsgQuoted; several), then the question with it: who no longer
// sees it and the space it leaves, who sees it for the first time, the space it goes to by its
// title and its list (SpaceWords), who sees it now, and that its versions
// so far stay with the space it leaves; a folder's pages that
// go between other spaces too, one such question after another.
const (
	msgMovePages   message = "%d pages (%s …)"
	msgMoveAskThen message = "%s %s"
	msgMoveAskLose message = "%s will no longer see %s, moved out of %s: in %s, %s it. Links to it on pages they see lead to no page."
	msgMoveAskGain message = "%s will be seen by %s (%s). Now %s it. New to it: %s."
	msgMoveAskSame message = "%s moves to %s, and the same people see it there: %s it, as %s it now."
	// A page's history doesn't cross spaces: each sentence ends with where
	// the versions so far stay (one page's, several).
	msgMoveAskKept     message = "%s Its earlier versions stay with %s."
	msgMoveAskKeptMany message = "%s Their earlier versions stay with %s."
	// The files of the space a page leaves that its links show, copied into
	// the uploads of the one it enters (Pages.MoveAsk, copiedSaid), by the
	// space's title, each by its name quoted (one page's, several), a copy
	// under another name with both.
	msgMoveAskCopies     message = "%s The files it shows are copied to %s: %s."
	msgMoveAskCopiesMany message = "%s The files they show are copied to %s: %s."
	msgMoveCopyAs        message = "%s as %s"
	// The links a moving page's text writes as plain text where it goes,
	// their targets not seen by everyone there (plainSaid): by the space's
	// title, the links as written (one page's, several), more than eight
	// the first eight and how many more.
	msgMoveAskPlain     message = "Links on it to pages not everyone in %s sees become plain text or lead to no page: %s."
	msgMoveAskPlainMany message = "Links on them to pages not everyone in %s sees become plain text or lead to no page: %s."
	msgMoveAskPlainMore message = "%s and %d more"
	// The pages an open share link would show where they go (gainsSaid): what
	// it leads to, the pages, the day it ends.
	msgMoveAskShared message = "Whoever has the share link to %s, without an account too, will read %s there, until %s."
)

// A task or a list moving to another space, asked first (spaceMoveQuestion),
// as a page's move is (msgMoveAskGain and msgMoveAskSame are the page's):
// who no longer sees it and the space it leaves, who sees it for the first
// time, the space it goes to by its title, and who sees it there; what
// moves: a list, a list's tasks (Delete… into a list of another space);
// whom what moves is given to who only reads where it goes, so it counts
// as no one's there (AssigneeGone).
const (
	msgSpaceMoveLose      message = "%s will no longer see %s, moved out of %s: in %s, %s it."
	msgSpaceMoveBoth      message = "%s will no longer see %s, moved out of %s, and %s will: in %s, %s it."
	msgSpaceMoveReadsOnly message = "In %s, %s can only read: tasks given to them will count as no one's."
	msgListQuoted         message = "the list “%s”"
	msgListTasksQuoted    message = "every task of “%s”"
)
