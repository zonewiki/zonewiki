// Messages: the texts an operation refuses with (refusal.go), in English,
// kept apart from the code that decides to refuse. Each is a constant of
// type message: its name is the key the code refuses with (msgNotFound),
// its value the text, a format of package fmt that takes the values handed
// over with the key. The texts of one area are in its own file
// (messages_notes.go …); this one has the types message and said and the
// texts more than one area uses.
//
// Adding a refusal: put its text in the area's file, under the operation it
// belongs to, and refuse with its name and its values:
// Refuse(msgNoNote, slug), RefuseAs(RefusedNotFound, msgNoNote, slug). A
// value is a name, a number, or something that says itself (an error, a
// refusal nested in another), handed over as the string or int it is when
// refusing: the text is put together only when it is read, so a value that
// changes after the call would change the message. The verbs a text may
// have are %s (a string, an error or a Stringer), %q (a string, quoted as
// strconv.Quote does), %d (an integer); a percent sign is written %% in
// every text, one without values too, since every text is formatted.
// A helper that says why something can't be done, for a refusal and for
// other doors too (ReadOnlyWhy: a refusal, a tool's error, an HTTP
// answer), returns a said: a key with its values, made by with
// (msgNoPage.With(slug)); RefuseSaid refuses with it, and a door that wants
// the text calls String(). So does a helper that says a part of a text
// (PlaceWho: "only alice"), handed over as the value of the text's %s;
// names say themselves in any language and stay strings (a nameList where
// the same value is a said at other times: namesOr).
// TestMessagesAreTheCatalogs holds the calls and the texts to this.

package wiki

import "fmt"

// message: a text of the catalog, a format its values are put into.
type message string

// said: a text of the catalog with its values, said before anyone has
// decided how it is told: a refusal (RefuseSaid), a tool's error, an HTTP
// answer. It holds its values until String() puts them in, so they are the
// strings and numbers they were when it was made, never a pointer to
// something that changes after. A said is a Stringer, so one can be the
// value of another text's %s.
type said struct {
	key    message
	values []any
}

// With: the text m with its values, said.
func (m message) With(values ...any) said { return said{m, values} }

// String: the text with its values put in its verbs.
func (s said) String() string { return fmt.Sprintf(string(s.key), s.values...) }

const (
	// msgNotFound: no such page or task, or not one the user may see.
	msgNotFound message = "Not Found"
)

// Who changes nothing and is told so when they try (WriteRefused), and
// who wasn't given a private place, making something in it (LacksPrivate).
const (
	// MsgVisitor: what a visitor is told about what only users do.
	MsgVisitor message = "Sign in to do this: without an account you can only read this wiki."
	// MsgReadOnly: what a viewer is told when they try to change something
	// shared.
	MsgReadOnly message = "You can read this wiki but not change it: you are a viewer. Ask an admin of this wiki."
	// MsgReadOnlyConnection: what an assistant is told when it tries to change
	// something through a connection that only reads.
	MsgReadOnlyConnection message = "This connection only reads: whoever connected you chose that. Nothing was changed. " +
		"Tell them what you would have written; to let you write, they end this connection on Connect an assistant and connect you again."
	// msgNoPrivate: what an asker that wasn't given the private pages
	// (LacksPrivate) is told when it would make or change something private.
	msgNoPrivate message = "This connection wasn't given your private pages, notes and tasks, so it can make none: " +
		"what it made there it couldn't see again. Use a shared page or a shared list (a task without a list goes to the private Inbox)."
)

// A place in a manual order: of the tasks (movesTo) and of My tasks
// (PositionMine).
const (
	msgPositionItself  message = "A task can't be put after or before itself"
	msgPositionUnknown message = "A position is top, bottom, after or before a task"
)

// A list named that isn't there: a task put in it (applyList,
// importTargetOf), a list to change (listForWrite, PinListOp,
// FollowListOp).
const (
	MsgNoList message = "No list #%s"
)

// A name in quotes: a page that moves (moveQuestion), a task an
// undo names (taskUndo.title).
const (
	msgQuoted message = "“%s”"
)

// Names in a row, more of them than are named (namesOr): the names, how
// many more.
const (
	msgNamesAndOthers message = "%s and %d others"
)

// How many pages (pagesSaid): one, more or none.
const (
	msgOnePage    message = "1 page"
	msgPagesCount message = "%d pages"
)

// Names in a row, the last after "and" (namesAnd), and people too many to
// name (people): the names before the last, the last; how many.
const (
	msgNamesAnd    message = "%s and %s"
	msgPeopleCount message = "%d people"
)

// Renaming what pages name, a tag (CheckTagRename) or a list (scanPages),
// when a page can't be read.
const (
	msgRenamePageUnreadable message = "Nothing was renamed: a page can't be read (Zonewiki's log says which)"
)
