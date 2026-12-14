// Messages of content (pages and tasks): the texts its refusals and
// answers say, a part of the catalog (go/internal/wiki/messages.go says how
// one is added; go/messages_guard_test.go holds them). The texts the wiki
// says too are exported, and the wiki names them content.MsgX. This file
// names the types message and said (of internal/said) and has the texts
// more than one of content's areas uses.

package content

import (
	"zonewiki/internal/access"
	saidpkg "zonewiki/internal/said"
)

// message: a text of the catalog, a format its values are put into
// (said.Message).
type message = saidpkg.Message

// said: a text of the catalog with its values, made by with
// (msgNoPage.With(slug)) and told by String() (said.Said).
type said = saidpkg.Said

// Who changes nothing and is told so when they try (WriteRefused), and
// who wasn't given a private place, making something in it (LacksPrivate).
const (
	msgNoPrivate = access.MsgNoPrivate
)

// A list named that isn't there: a task put in it (applyList,
// importTargetOf), a list to change (listForWrite, PinListOp,
// FollowListOp).
const (
	MsgNoList message = "No list #%s"
)

// A list op's registries refused at their landing and dropped, beside
// what else it saved: another place's pins (landApart), a rename's
// pages and task files (ApplyListRename).
const (
	msgListsNotSaved message = "the change of the lists is not saved"
	// msgListsMadeInPart: a list's op made, what follows it in another
	// space (a pin, a page's or a task's address) not saved there.
	msgListsMadeInPart message = "the change is made, but what follows it in another space is not saved there"
)

// Names in a row, the last after "and" (NamesAnd), and people too many to
// name (people): the names before the last, the last; how many.
const (
	MsgPeopleCount message = "%d people"
)

// Renaming what pages name, a tag (CheckTagRename) or a list (scanPages),
// when a page can't be read, or a list (scanPages) when the pages can't be
// listed.
const (
	msgRenamePageUnreadable message = "Nothing was renamed: a page can't be read (Zonewiki's log says which)"
	msgRenamePagesUnlisted  message = "Nothing was renamed: the pages can't be listed (Zonewiki's log says why)"
)

// Moving pages to another space, asked first (MoveQuestion): what moves
// (one page: tasklogic.MsgQuoted; several), then the question with it: who no longer
// sees it and the space it leaves, who sees it for the first time, the space it goes to by its
// title and its list (SpaceWords), who sees it now, and that its versions
// so far stay with the space it leaves; a folder's pages that
// go between other spaces too, one such question after another.
const (
	MsgMovePages   message = "%d pages (%s …)"
	msgMoveAskThen message = "%s %s"
	msgMoveAskLose message = "%s will no longer see %s, moved out of %s: in %s, %s it. Links to it on pages they see lead to no page."
	MsgMoveAskGain message = "%s will be seen by %s (%s). Now %s it. New to it: %s."
	MsgMoveAskSame message = "%s moves to %s, and the same people see it there: %s it, as %s it now."
	// A page's history doesn't cross spaces: each sentence ends with where
	// the versions so far stay (one page's, several).
	MsgMoveAskKept     message = "%s Its earlier versions stay with %s."
	MsgMoveAskKeptMany message = "%s Their earlier versions stay with %s."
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

// A task moved to another space and its comments changed in one write
// (applyList, taskMoveAsked): the move is a change of its own.
const (
	msgTaskMoveAlone message = "A move to another space is a change of its own: move the task first, then change its comments"
)
