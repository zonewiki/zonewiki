// Messages of the notes (quicknotes.go), in the order of its calls.

package pages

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
	// msgNoteLinksPlain: the note's links to pages its readers there
	// don't all see would be written as their words (noteLinksFiled),
	// which wants a yes to a question that lists them.
	msgNoteLinksPlain message = "“%s” links to pages not everyone who reads “%s” sees, so nothing was appended. Take those links out of the note first."
)
