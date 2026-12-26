package guards

// pagesForDoors: the names declared at package pages' top that the doors
// (web, mcp, main, wikitest, and every other package not below pages)
// may name as pages.X. They are the 15 names the wiki forwarded to them
// as wiki.X (contentnames.go's pages part, gone since Wiki holds its
// Pages as a named field). Pages' methods and fields aren't listed: a
// door reaches them on the wiki's own Pages (wk.Pages.X), as it reached
// them as wk.X before.
var pagesForDoors = []string{
	// Types a door is handed by the wiki's pages: an edit's save and its
	// merge, a page's new text, a deleted page shown.
	"DeletedPageShown", "EditorSave", "MergeOutcome", "PageNewText",
	// Limits a door keeps to: names alike in a folder, an undo's size.
	"MaxSameName", "UndoMost",
	// Pure functions of a text, a name or an error: an edit's conflicts
	// and links, a write done in part, a page that isn't there, an upload
	// moved meanwhile, a note pending, the changes an undo refused named
	// again in Changes' address, the old copy a move across stores kept
	// (said in fixed words after the web's move), a tag's rename made in
	// some spaces only, the private space a move emptied, still there.
	"ConflictBlocks", "EmptiedSpaceSaid", "IsNoPage", "MdLinkMisses", "OldCopy", "Partly",
	"PendingNote", "PendingPagesNote", "TagRenamedInPartSaid", "UndoRefusedNames", "UploadedMeanwhile",
	// A pure function of a typed name: the refusal of one the layout's
	// Slug slugs to nothing (a climb, "!!!"), which the web's new page,
	// rename and Move folder… say rather than slug it into another name.
	"NameUnusable",
	// A refusal a door tells apart (errors.Is) to send its code, not its
	// words, back to the dialog: a move changed meanwhile, or waiting for
	// the next start to finish an earlier one, or held
	// by old copies an earlier one left (as changed, as taking them away failed, or behind a new copy
	// not landed whole).
	// The grep's says that its hits aren't all, which the tool adds to them.
	"ErrGrepPartUnread", "ErrMoveChangedMeanwhile", "ErrMoveWaitsForStart", "ErrMoveCopiesLeft", "ErrMoveCopiesTakenBack", "ErrMoveCopiesNotWhole",
	// A pure function of a text: its links written from the top, which
	// zonewiki space adopt's report counts in a folder's pages (design-8
	// section 5).
	"LinksFromTop",
	// What the wiki's WaitingDrafts hands zonewiki export: whose a draft
	// left is and of which page, nothing of its text.
	"WaitingDraft",
}

// pagesForLayers: what a layer above pages, below the doors, may name of
// pages beside pagesForDoors, by its folder (tests included).
// Content makes the wiki's Pages (content.New),
// holds it and builds its undo, changes and tag renames on pages'; spaces
// writes and moves a space's pages through it; the wiki holds the same
// Pages as its field and writes the getting started pages.
var pagesForLayers = map[string][]string{
	"internal/content": {"New", "Pages", "AskedOnce", "AsWritten", "LinksLeft", "PageWrite", "PagesWrite", "Renames", "SplitSeen", "Uncommitted",
		"UndoAsk", "UndoBatch", "UndoPlan", "UploadPlan", "MsgPageChangedMeanwhile", "MsgPageNoHistory", "MsgTagRenameBadName",
		"MsgTagRenameMerges", "MsgTagRenameNewEmpty", "MsgTagRenameNoTag", "MsgTagRenameReadOnly", "MsgTagRenameUnchanged", "MsgTagRenameWhich",
		"MsgTasksChangedMeanwhile", "MsgUndoAlreadyPages", "MsgUndoAlreadyPagesAndTasks", "MsgUndoChangedSince",
		"MsgUndoFileUnreadable", "MsgUndoHowMany", "MsgUndoMovedPage", "MsgUndoPageUncommitted", "MsgUndoTooOld", "SpacesLinksMessage"},
	"internal/spaces": {"LinksLeft", "PageWrite", "PagesWrite", "UploadPlan"},
	"internal/wiki":   {"Pages", "PageWrite", "PagesWrite", "WithLineAdded", "ImportInto", "BaseBytes", "BaseCount"},
}
