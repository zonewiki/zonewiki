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
// what else it saved: another place's pins (commitApart), a rename's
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
