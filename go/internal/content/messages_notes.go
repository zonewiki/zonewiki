// Messages of the notes (quicknotes.go), in the order of its calls.

package content

// Making a note (CreateQuicknote).
const (
	msgNoteNameInvalid message = "'%s' can't name a note"
	msgNoteNotMade     message = "'%s' can't be made a note"
)

// Finding the note to change (NotePath).
const (
	msgNoNote  message = "There is no note “%s”"
	msgNotNote message = "%s is not a note"
)

// Moving a note into the wiki (MoveQuicknote).
const (
	msgNotePageNameMissing message = "Give the page a name"
	msgNoteNameStillNote   message = "That name would still be a note"
)

// Appending a note to a page (AppendQuicknote).
const (
	msgNoteHeadingLines   message = "A section's heading is one line"
	msgNoteTargetMissing  message = "Choose a page"
	msgNoteNoTarget       message = "There is no page “%s”"
	msgNoteTargetIsNote   message = "Choose another page than this note"
	msgNoteHeadingMissing message = "Give the section a heading"
	msgNoteSectionExists  message = "“%s” already has a section “%s”"
)
