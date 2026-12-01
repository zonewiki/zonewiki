// Messages: the texts an operation refuses with (refusal.go), in English,
// kept apart from the code that decides to refuse. Each is a constant of
// type message: its name is the key the code refuses with (msgNotFound),
// its value the text, a format of package fmt that takes the values handed
// over with the key. The texts of one area are in its own file
// (messages_notes.go …); this one has the type, the pass-through text and
// the texts more than one area uses.
//
// Adding a refusal: put its text in the area's file, under the operation it
// belongs to, and refuse with its name and its values:
// refuse(msgNoNote, slug), refuseAs(refusedNotFound, msgNoNote, slug). A
// value is a name, a number, or something that says itself (an error, a
// refusal nested in another), handed over as the string or int it is when
// refusing: the text is put together only when it is read, so a value that
// changes after the call would change the message. The verbs a text may
// have are %s (a string, an error or a Stringer), %q (a string, quoted as
// strconv.Quote does), %d (an integer); a percent sign is written %% in
// every text, one without values too, since every text is formatted.
// TestMessagesAreTheCatalogs holds the calls and the texts to this.
package main

import "fmt"

// message: a text of the catalog, a format its values are put into.
type message string

// format: the text with values put in its verbs.
func (m message) format(values []any) string { return fmt.Sprintf(string(m), values...) }

const (
	// msgPassedOn: a text made elsewhere, passed on whole (refuseText).
	msgPassedOn message = "%s"

	// msgNotFound: no such page or task, or not one the user may see.
	msgNotFound message = "Not Found"
)

// A place in a manual order: of the tasks (movesTo) and of My tasks
// (positionMine).
const (
	msgPositionItself  message = "A task can't be put after or before itself"
	msgPositionUnknown message = "A position is top, bottom, after or before a task"
)

// A list named that isn't there: a task put in it (applyList,
// importTargetOf), a list to change (listForWrite, pinListOp,
// followListOp).
const (
	msgNoList message = "No list #%s"
)

// Renaming what pages name, a tag (checkTagRename) or a list (scanPages),
// when a page can't be read.
const (
	msgRenamePageUnreadable message = "Nothing was renamed: a page can't be read (Zonewiki's log says which)"
)
