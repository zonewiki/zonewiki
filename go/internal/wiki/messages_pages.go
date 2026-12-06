// Messages of the pages: page operations (pageops.go), imports,
// places' folders, the search, uploads, room and the example pages, in
// the order of their calls.

package wiki

// Deleting a page (DeletePageOp).
const (
	msgPageHomeNotDeleted message = "%s is the home page; it can't be deleted"
)

// Putting a page back to a version (RestorePageOp).
const (
	msgPageNoHistory        message = "There is no history: git isn't installed where Zonewiki runs."
	msgPageVersionHasNoText message = "Version %s of %s has no text (the page was deleted then); pick the version before it."
	msgPageAlreadyVersion   message = "%s already reads as version %s."
)

// Bringing a move back whole (RestoreMoveOp).
const (
	msgNoMoveToBringBack message = "No move %s to bring back here: Changes lists the changes."
	msgMoveBackTaken     message = "Nothing was restored: pages are at these names again: %s"
	msgMoveBackAlready   message = "The pages of this move are back already, as they were."
	msgMoveBackGuide     message = "Nothing was restored: %s is among the pages. %s"
)

// Writing pages (writePagesOp).
const (
	msgPageHiddenFolder message = "“%s”: pages can't go in folders starting with '_' or '.'"
	msgPageExists       message = "A page named %q already exists"
	msgPageNamedTwice   message = "“%s” is named twice"
)

// Linking to a new page in a folder (LinkNewOp).
const (
	msgNoPage            message = "No page %q"
	msgPageNothingToMake message = "There is nothing to make there: the page is there already, or it isn't a shared page's name"
)

// Pointing a link at another page (RelinkOp).
const (
	msgPageNotLookedFor message = "“%s” isn't a page of the name “%s” was looking for"
)

// Pointing a page's links (pointLinksOp).
const (
	msgPageNoLinkTo message = "“%s” has no link to “%s”"
)

// Renaming a page (CheckRename).
const (
	msgPageHomeNotRenamed message = "%s is the home page; it can't be renamed"
	msgPageAlreadyCalled  message = "The page is already called %s"
)

// Where a page may go (checkTarget).
const (
	msgPageFolderNotYours message = "“%s”: %s"
)

// A folder that isn't the user's, the part after its name (NotYoursFolder):
// a group's they aren't in, another user's; or, with users, what is no
// one's by its name alone (keptNowhere): the name of spaces/ itself,
// private/ or groups/ at the wiki's top.
const (
	msgFolderGroupNotYours message = "that folder is a space's you aren't in"
	msgFolderUserNotYours  message = "that folder is another user's"
	msgFolderSpacesItself  message = "%s/ holds only the users' and the groups' folders: nothing is kept in it itself, nor under its name"
	msgFolderClosed        message = "%s/ at the wiki's top is no one's: no one sees what lies there or under its name, and nothing can be kept there"
)

// Moving a folder (CheckFolderMove).
const (
	msgFolderAlreadyCalled    message = "The folder is already called %s"
	msgFolderIntoItself       message = "%s/ can't move into a folder inside itself"
	msgPageHiddenFolderQuoted message = "%q: pages can't go in folders starting with '_' or '.'"
	msgNoFolder               message = "No folder %q"
	msgFolderMoveNotYours     message = "Nothing was moved: %s/ holds pages that aren't yours to move, or they would land in a private folder not yours, in the folder of a group you aren't in, or in a folder no one sees (spaces/ itself, private/ or groups/ at the top). Move the pages one by one."
	msgFolderMoveCantBePage   message = "Nothing was moved: %s can't be a page (a folder on the way is a link, or a name the files can't have)"
	msgFolderMovePagesExist   message = "These pages already exist, so nothing was moved: %s"
	msgFolderNothingMoved     message = "Nothing was moved: %s"
)

// A moving page's uploads taken along (planUploads, shareUploads).
const (
	msgMoveUploadInTheWay   message = "“%s” can't take the files it shows along: %s is in the way there. Nothing was moved"
	msgMoveUploadUnreadable message = "“%s” can't take the files it shows along: %s can't be read. Nothing was moved"
	msgMoveUploadNotWritten message = "nothing was moved: “%s” can't take the files it shows along, %s can't be written there"
	msgMovedPageNotWritten  message = "nothing was moved: “%s” can't be written where it goes, with its links to the files it takes along"
)

// Renaming a tag (CheckTagRename).
const (
	msgTagRenameWhich     message = "Which tag? The name is empty"
	msgTagRenameNewEmpty  message = "The new name is empty"
	msgTagRenameBadName   message = "A tag's name can't contain [ ] , | = or a line break"
	msgTagRenameNoTag     message = "There is no such tag: no task or page you see has it"
	msgTagRenameMerges    message = "#%s is already in use. Renaming #%s to it merges the two: their tasks then carry one tag."
	msgTagRenameUnchanged message = "The tag is already called #%s"
)

// The folder an import goes into (checkImportFolder).
const (
	msgImportFolderBadName message = "%q can't be a folder's name: name one like my-notes or projects/my-notes"
	msgImportFolderIsPlace message = "“%s” holds the place's other pages: import into a new folder inside it"
	msgImportFolderExists  message = "A folder named “%s” is there already: import into a new one, so nothing clashes"
)

// Writing what is imported (ImportOp).
const (
	msgImportNothing           message = "There is nothing to import"
	msgImportPageOutside       message = "Nothing was imported: “%s” isn't in %s/"
	msgImportBadUploadName     message = "Nothing was imported: %q can't be an upload's name there"
	msgImportUploadedMeanwhile message = "Nothing was imported: a file named %q was uploaded there meanwhile. Import again."
	msgImportNoSuchFile        message = "Nothing was imported: %q is no file of what was imported"
)

// Undoing changes (UndoChangesOp).
const (
	msgUndoHowMany message = "Name one change to undo, or up to %d"
)

// A change to undo (undoRefusal).
const (
	msgUndoNoChange      message = "No change %q; history lists them."
	msgUndoOtherFiles    message = "Change %s changed %s too, which Undo doesn't put back: only changes of pages, uploads and tasks are undone."
	msgUndoMovedOut      message = "Change %s took a task to another space or restored one from Moved out, which Undo doesn't put back: move it back (asked first), or restore it from Moved out."
	msgUndoWhatFiles     message = "files"
	msgUndoWhatTaskFiles message = "a list or a task's files"
	msgUndoMovedPage     message = "Change %s moved a page: rename it back instead."
	msgUndoUpgrade       message = "Change %s re-pointed the links to the folders the upgrade moved into spaces/, which Undo doesn't put back: undone, they would lead where no page is."
	msgUndoTooOld        message = "Change %s is older than the wiki's latest %d changes, too far back for Undo: a page's History restores any of its versions."
)

// What undoing would do (planUndo).
const (
	msgUndoAlreadyPagesAndTasks message = "The pages and tasks already are as they were before."
	msgUndoAlreadyPages         message = "The pages already are as they were before."
)

// Putting a file back (undoPlan.file).
const (
	msgUndoNotAnUpload     message = "%s can't be put back: it is no file of its folder's uploads now."
	msgUndoChangedSince    message = "%s was changed again since: undoing would take that along. Its history has every version."
	msgUndoHistoryLost     message = "%s: its history doesn't hold these changes anymore."
	msgUndoFileUncommitted message = "%s was changed on disk and that isn't committed yet: undoing would take that along."
	msgUndoPageUncommitted message = "%s has changes not committed yet: commit them first (or undo them in its editor)."
)

// Putting an upload back (undoPlan.upload).
const (
	msgUndoFileUnreadable message = "%s: the file before the change can't be read."
)

// Putting a page back (undoPlan.page).
const (
	msgUndoTextUnreadable message = "%s: its text before the change can't be read."
)

// Uploading a zip to import (importUpload).
const (
	MsgImportZipTooLarge message = "The zip is too large: an upload may be at most %s (upload-max in the wiki's settings)."
	MsgImportChooseZip   message = "Choose the zip file to import."
)

// Unpacking the zip (UnpackImport).
const (
	msgImportTooManyFiles   message = "The zip holds more than %d files and folders, more than one import takes. Import its folders in parts, each into a folder of its own; links between the parts then lead nowhere until you point them again."
	msgImportNoRoom         message = "The wiki has no room for what the zip holds: it has room for %s more."
	msgImportUnpacksTooMuch message = "The zip holds too much: it may unpack to at most %s."
	msgImportZipBroken      message = "Nothing was imported: %s."
)

// Converting the zip's notes (ConvertImport).
const (
	msgImportNoNotes message = "The zip holds no markdown notes (.md files): there is nothing to import."
)

// Moving a place's folder whole (folderMoveRefused).
const (
	msgPlaceFolderCantBePage   message = "Nothing was moved: %s can't be a page (a folder on the way is a link, or a name the files can't have)."
	msgPlaceFolderWouldBeGuide message = "Nothing was moved: %s would be a page a guide pulls in, which every user's assistant follows, so only an admin of this wiki changes it. Choose another name, or ask an admin."
)

// Moving a place's folder into another place (moveFolderInto).
const (
	msgShareFolderExists message = "There is a folder %q in the wiki already: give the pages' folder another name."
)

// Searching the pages' text (GrepPages).
const (
	msgGrepTookTooLong message = "the search took longer than %ds; try a simpler pattern"
	msgGrepTooHard     message = "the search failed: the pattern is too hard to match; try a simpler one"
	// msgGrepBadPattern: git grep's own words for what is wrong with the
	// pattern ("-e option, '(': missing closing parenthesis"), passed on
	// whole: only git knows them.
	msgGrepBadPattern message = "%s"
)

// Storing an upload (StoreUpload).
const (
	msgUploadBadName message = "%q can't be an upload's name there"
)

// Room in the wiki (CheckRoom).
const (
	msgStorageFull message = "The wiki is full: %s of %s used. Delete pages or files to make room."
)

// Adding the example pages (ExamplePagesOp).
const (
	msgPageNoHome message = "No home page"
)

// Changing a guide (ReadOnlyWhy): the wiki's, a space's.
const (
	// msgGuide: what an editor is told when they try to change a guide.
	msgGuide message = "Only an admin of this wiki can change this page: it is a guide, which every user's assistant " +
		"follows (or a page a guide pulls in). Ask an admin of this wiki."
	// MsgSpaceGuide: the same of a space's guide (the main space's folder
	// guides, a made space's), which only the space's owners change; its
	// title.
	MsgSpaceGuide message = "Only an owner of the space %s can change this page: it is a guide, which the " +
		"assistant of everyone in the space follows (or a page a guide pulls in). Ask one of its owners."
)

// A page's name or title a person may have typed (NameRefused, TitleRefused).
const (
	msgPageNameDevice message = "A page or folder can't be named %q: Windows reads that as a device's name, so the wiki's files couldn't be copied there. Pick another name."
	msgPageNameColon  message = "A page or folder can't have a ':' in its name (%q): Windows can't store such a file. Pick another name."
	// msgPageNameTilde: a "~" outside the users' folder, as their folders
	// were spelled before it (spaces/~alice/x): of the name alone, the
	// same whoever asks and whatever lies there; %s is UserFolder's.
	msgPageNameTilde  message = `A page or folder can't have a "~" in its name (%q): only the folder of the personal spaces is called so, and a personal space's pages are in %s/.`
	msgPageTitleLines message = "A page's title is one line"
)

// Who sees what is kept in a place (PlaceWho): everyone, the main space
// without everyone in it (its title and its people, or nobody), one user,
// a group (its name and its people, or nobody), nobody.
const (
	msgPlaceWhoEveryone message = "everyone who uses this wiki"
	msgPlaceWhoMain     message = "the space %s (%s)"
	msgPlaceWhoGuide    message = "every user of this wiki (the wiki's guide)"
	msgPlaceWhoUser     message = "only %s"
	msgPlaceWhoGroup    message = "@%s (%s)"
	msgPlaceWhoNobody   message = "nobody"
)

// Moving pages to another space, asked first (moveQuestion): what moves
// (one page: msgQuoted; several), then the question with it: who no longer
// sees it and the space it leaves, who sees it for the first time, the space it goes to by its
// title and its list (spaceWords), who sees it now, and that its versions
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
)

// A space as a move's question names it (spaceWords): the main space, the
// wiki's guide (its title, its list, its list with its verb), a user's
// personal space, a list of more than eight entries, the list with its
// verb (one entry, several).
const (
	msgSpaceMain     message = "the main space"
	msgSpaceGuide    message = "the wiki's guide, written by admins"
	msgGuideList     message = "every user"
	msgGuideSees     message = "every user reads"
	msgSpacePersonal message = "the personal space of %s"
	msgSpaceEntries  message = "%d entries"
	msgListSees      message = "%s sees"
	msgListSee       message = "%s see"
)

// A space's list as its mark says it where an entry reads
// (whoReadsWrites): the entries that read, and those that write, with
// their verb (one entry, several).
const (
	msgListReads  message = "%s reads"
	msgListRead   message = "%s read"
	msgListWrites message = "%s writes"
	msgListWrite  message = "%s write"
)
