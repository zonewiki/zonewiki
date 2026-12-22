package main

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
	// some spaces only.
	"ConflictBlocks", "IsNoPage", "MdLinkMisses", "OldCopy", "Partly",
	"PendingNote", "PendingPagesNote", "TagRenamedInPartSaid", "UndoRefusedNames", "UploadedMeanwhile",
	// A pure function of a typed name: the refusal of one the layout's
	// Slug slugs to nothing (a climb, "!!!"), which the web's new page,
	// rename and Move folder… say rather than slug it into another name.
	"NameUnusable",
	// A refusal a door tells apart (errors.Is) to send its code, not its
	// words, back to the dialog: a move changed meanwhile, or waiting for
	// the next start to finish an earlier one (or that unread), or held
	// by old copies an earlier one left (as changed, or behind a new copy
	// not landed whole).
	// The grep's says that its hits aren't all, which the tool adds to them.
	"ErrGrepPartUnread", "ErrMoveChangedMeanwhile", "ErrMoveWaitsForStart", "ErrMoveWaitsUnread", "ErrMoveCopiesLeft", "ErrMoveCopiesNotWhole",
	// A pure function of a text: its links written from the top, which
	// zonewiki space adopt's report counts in a folder's pages (design-8
	// section 5).
	"LinksFromTop",
}

// pagesNotForDoors: the rest of package pages' exported top-level names,
// which only the wiki, pages' own code and tests, and the layers
// pagesForLayers names may name.
var pagesNotForDoors = []string{
	// The constructor and the type: a door that made a Pages of its own
	// (pages.New, or &pages.Pages{}) would have its own page caches and
	// edit bases beside the wiki's, which the wiki's writes don't keep
	// current. A door uses the wiki's, wk.Pages, without naming its type.
	"New", "Pages",
	// The writes a layer above hands pages (a page, pages in one commit),
	// an import's target and the line it adds to an index.
	"ImportInto", "ImportLine", "PageWrite", "PagesWrite", "WithLineAdded",
	// An undo's plan, batch and question, the changes' renames and what a
	// reader saw of them, the uncommitted pages, the links a move left.
	"AsWritten", "LinksLeft", "Renames", "SplitSeen", "Uncommitted", "UndoAsk", "UndoBatch", "UndoPlan",
	// A move's uploads: its plan, a page's text with them taken along, the
	// references in a text, the staging folder's prefix.
	"StagingPrefix", "TakenText", "UploadPlan", "UploadRefs",
	// The text walks of a move's links and uploads, split by side for the
	// format step (design-6c, 6c0), what they hand their funcs, how a
	// raw-HTML link is escaped, and the overlap they refuse; the walk that
	// finds every link the format rewrites and which hrefs may name a page (6c2a).
	"WalkLinks", "WalkFormatLinks", "PageHref", "WalkFormatUploads", "ParseUploadRef", "UploadRef", "AttrHref",
	// A draft a user left, as its file holds it, which the format re-keys (6c4b).
	"LeftDraft",
	// An error's detail for the log, the first of two errors, the old
	// copies a move across stores kept.
	"ErrLogDetail", "ErrOrElse", "OldCopiesKept",
	// The bases an edit's merge keeps, their count and size.
	"BaseBytes", "BaseCount",
	// A space's store renamed whole by Share… or Make private (its keys
	// and owners), which content's steps hand the pages' re-pointing.
	"StoreRename",
	// A deleted page as the list has it, a page as a listing has it, what
	// a replace did (its fields read unnamed).
	"DeletedPage", "PageListed", "PagesReplaced",
	// Who else edits a page, which the web hands on as JSON unnamed.
	"EditingUser",
	// The refusals' and questions' words, which content's and spaces'
	// operations say and their tests compare.
	"MsgFolderDeleteUnread", "MsgFolderMoveNotYours", "MsgFolderMoveUnread", "MsgPageChangedMeanwhile", "MsgPageNoHistory",
	"MsgTagRenameBadName", "MsgTagRenameMerges", "MsgTagRenameNewEmpty", "MsgTagRenameNoTag", "MsgTagRenameUnchanged",
	"MsgTagRenameWhich", "MsgTasksChangedMeanwhile", "MsgUndoAlreadyPages", "MsgUndoAlreadyPagesAndTasks", "MsgUndoChangedSince",
	"MsgUndoFileUnreadable", "MsgUndoHowMany", "MsgUndoMovedPage", "MsgUndoPageUncommitted", "MsgUndoTooOld", "SpacesLinksMessage",
}

// pagesForLayers: what a layer above pages, below the doors, may name of
// pages beside pagesForDoors, by its folder (tests included); each name
// is on pagesNotForDoors. Content makes the wiki's Pages (content.New),
// holds it and builds its undo, changes and tag renames on pages'; spaces
// writes and moves a space's pages through it; the wiki holds the same
// Pages as its field and writes the getting started pages.
var pagesForLayers = map[string][]string{
	"internal/content": {"New", "Pages", "AsWritten", "LinksLeft", "PageWrite", "PagesWrite", "Renames", "SplitSeen", "Uncommitted",
		"UndoAsk", "UndoBatch", "UndoPlan", "UploadPlan", "MsgPageChangedMeanwhile", "MsgPageNoHistory", "MsgTagRenameBadName",
		"MsgTagRenameMerges", "MsgTagRenameNewEmpty", "MsgTagRenameNoTag", "MsgTagRenameUnchanged", "MsgTagRenameWhich",
		"MsgTasksChangedMeanwhile", "MsgUndoAlreadyPages", "MsgUndoAlreadyPagesAndTasks", "MsgUndoChangedSince",
		"MsgUndoFileUnreadable", "MsgUndoHowMany", "MsgUndoMovedPage", "MsgUndoPageUncommitted", "MsgUndoTooOld", "SpacesLinksMessage", "StoreRename"},
	"internal/spaces": {"ErrLogDetail", "ErrOrElse", "LinksLeft", "OldCopiesKept", "PageWrite", "PagesWrite", "UploadPlan", "UploadRefs",
		"MsgFolderDeleteUnread", "MsgFolderMoveNotYours", "MsgFolderMoveUnread"},
	"internal/reformat": {"WalkFormatLinks", "PageHref", "WalkFormatUploads", "ParseUploadRef", "UploadRef", "AttrHref", "LeftDraft"},
	"internal/wiki":     {"Pages", "PageWrite", "PagesWrite", "WithLineAdded", "ImportInto", "BaseBytes", "BaseCount"},
}
