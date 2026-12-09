// Messages: the texts an operation refuses with (package refusal), in English,
// kept apart from the code that decides to refuse. Each is a constant of
// type message: its name is the key the code refuses with (msgNoNote),
// its value the text, a format of package fmt that takes the values handed
// over with the key. The texts of one area are in its own file
// (messages_notes.go …); this one names the types message and said (of
// internal/said) and has the texts more than one area uses.
//
// Adding a refusal: put its text in the area's file, under the operation it
// belongs to, and refuse with its name and its values:
// refusal.Refuse(msgNoNote, slug), refusal.RefuseAs(refusal.RefusedNotFound,
// msgNoNote, slug). A value is a name, a number, or something that says
// itself (an error, a refusal nested in another), handed over as the string
// or int it is when refusing: the text is put together only when it is
// read, so a value that changes after the call would change the message. The verbs a text may
// have are %s (a string, an error or a Stringer), %q (a string, quoted as
// strconv.Quote does), %d (an integer); a percent sign is written %% in
// every text, one without values too, since every text is formatted.
// A helper that says why something can't be done, for a refusal and for
// other doors too (ReadOnlyWhy: a refusal, a tool's error, an HTTP
// answer), returns a said: a key with its values, made by with
// (msgNoPage.With(slug)); refusal.RefuseSaid refuses with it, and a door
// that wants the text calls String(). So does a helper that says a part of a text
// (PlaceWho: "only alice"), handed over as the value of the text's %s;
// names say themselves in any language and stay strings (a tasksyntax.NameList where
// the same value is a said at other times: NamesOr).
// TestMessagesAreTheCatalogs holds the calls and the texts to this.

package wiki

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
	MsgVisitor  = access.MsgVisitor
	MsgReadOnly = access.MsgReadOnly
	// MsgEmailRequired: what a user without a confirmed mail address is
	// told where the wiki requires one (require-email, NeedsEmail): on the
	// Notifications tab, and with a request refused until they confirm.
	MsgEmailRequired      message = "Confirm your mail address to go on: this wiki asks every account for one."
	MsgReadOnlyConnection         = access.MsgReadOnlyConnection
	msgNoPrivate                  = access.MsgNoPrivate
)

// A list named that isn't there: a task put in it (applyList,
// importTargetOf), a list to change (listForWrite, PinListOp,
// FollowListOp).
const (
	MsgNoList message = "No list #%s"
)

// How many pages (pagesSaid): one, more or none.
const (
	msgOnePage    message = "1 page"
	msgPagesCount message = "%d pages"
)

// Names in a row, the last after "and" (NamesAnd), and people too many to
// name (people): the names before the last, the last; how many.
const (
	msgPeopleCount message = "%d people"
)

// Renaming what pages name, a tag (CheckTagRename) or a list (scanPages),
// when a page can't be read.
const (
	msgRenamePageUnreadable message = "Nothing was renamed: a page can't be read (Zonewiki's log says which)"
)
