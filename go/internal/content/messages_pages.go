// Messages of the pages: page operations (pageops*.go), imports,
// places' folders, the search, uploads, room and the example pages, in
// the order of their calls.

package content

import "zonewiki/internal/access"

// Deleting a page (DeletePageOp).
const (
	msgPageHomeNotDeleted message = "%s is the home page; it can't be deleted"
)

// Putting a page back to a version (RestorePageOp).
const (
	msgPageNoHistory        message = "There is no history: this wiki keeps no versions of its pages."
	msgPageVersionHasNoText message = "Version %s of %s has no text (the page was deleted then); pick the version before it."
	msgPageAlreadyVersion   message = "%s already reads as version %s."
)

// Writing pages (WritePagesOp).
const (
	msgPageExists     message = "A page named %q already exists"
	msgPageNamedTwice message = "“%s” is named twice"
	msgPageFileInWay  message = "“%s”: a file is where a folder on its way would be"
	// msgPageChangedMeanwhile: a page changed between its read and the
	// write (storage.ErrChanged).
	msgPageChangedMeanwhile message = "Nothing was written: “%s” was changed meanwhile. Open it again and write again."
	// msgTasksChangedMeanwhile: a tag's rename or an undo whose task
	// file changed between its read and its write (taskfiles.ErrChanged,
	// storage.ErrChanged), the file not named.
	msgTasksChangedMeanwhile message = "Nothing was written: the tasks were changed meanwhile. Try again."
	// msgPageChangedCallAgain: the same, said to an assistant
	// (replace_in_pages).
	msgPageChangedCallAgain message = "Nothing was written: “%s” was changed meanwhile. Read it again and call again."
	// msgPageSetAsideNotReloaded: Set aside's text committed, the page
	// changed before it was put back (SetAsideOp's second write).
	msgPageSetAsideNotReloaded message = "Your text is set aside in the history of “%s”, but the page was changed meanwhile and was not reloaded. Open it again."
)

// Linking to a new page in a folder (LinkNewOp).
const (
	msgNoPage                    = access.MsgNoPage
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
// a group's they aren't in, another user's; or what is no
// one's by its name alone (KeptNowhere): the name of spaces/ itself.
const (
	msgFolderGroupNotYours message = "that folder is a space's you aren't in"
	msgFolderUserNotYours  message = "that folder is another user's"
	msgFolderSpacesItself  message = "%s/ holds only the users' and the groups' folders: nothing is kept in it itself, nor under its name"
)

// Moving a folder (CheckFolderMove).
const (
	msgFolderAlreadyCalled  message = "The folder is already called %s"
	msgFolderIntoItself     message = "%s/ can't move into a folder inside itself"
	msgFolderSpaceTop       message = "Nothing was moved: %s/ is a space's own folder, or holds spaces, and isn't moved: move the folders in it"
	msgFolderPrivateTop     message = "Nothing was moved: %s/ is a private space's folder: Share… or Remove on Spaces moves a private space"
	msgNoFolder             message = "No folder %q"
	MsgFolderMoveNotYours   message = "Nothing was moved: %s/ holds pages that aren't yours to move, or they would land on a guide you may not change, in a space you aren't in, or in a folder of spaces/ that is no one's. Move the pages one by one."
	msgFolderMoveCantBePage message = "Nothing was moved: %s can't be a page (a folder on the way is a link, or a name the files can't have)"
	msgFolderMovePagesExist message = "These pages already exist, so nothing was moved: %s"
	MsgFolderMoveUnread     message = "Nothing was moved: %s/ holds a page that couldn't be read. Try again later, or move the pages one by one."
	MsgFolderDeleteUnread   message = "Nothing was deleted: %s/ holds a page that couldn't be read. Try again later, or delete the pages one by one."
	msgFolderNothingMoved   message = "Nothing was moved: %s"
)

// A moving page's uploads taken along (planUploads, MoveWithLinks).
const (
	msgMoveUploadInTheWay   message = "“%s” can't take the files it shows along: %s is in the way there. Nothing was moved"
	msgMoveUploadUnreadable message = "“%s” can't take the files it shows along: %s can't be read. Nothing was moved"
	// msgMoveChangedMeanwhile: a page or a file the move writes was made
	// or changed between the move's reads and its write
	// (storage.ErrChanged): a page made where one goes, a file where a
	// copy goes.
	// msgMoveNotWritten: the move's landing failed with nothing moved (a
	// full disk, a file too large): the cause goes to the log.
	msgMoveNotWritten message = "nothing was moved: “%s” can't be written where it goes, with the files it takes along"
	// msgMoveNotWrittenNoPage: the same of a move that named no page (a
	// failed landing of an empty move).
	msgMoveNotWrittenNoPage message = "nothing was moved: the move couldn't be written"
	msgMoveChangedMeanwhile message = "Nothing was moved: a page or a file the move writes was changed meanwhile. Move it again."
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
	msgImportUploadUnwritable  message = "Nothing was imported: %q can't be written now (see Zonewiki's log)"
	// msgImportChangedMeanwhile: a page the import replaces changed
	// between its look and the write (storage.ErrChanged).
	msgImportChangedMeanwhile message = "Nothing was imported: “%s” was changed meanwhile. Import again."
	msgImportNoSuchFile       message = "Nothing was imported: %q is no file of what was imported"
)

// Undoing changes (UndoChangesOp).
const (
	msgUndoHowMany message = "Name one change to undo, or up to %d"
)

// A change to undo (undoRefusal).
const (
	msgUndoNoChange      message = "No change %q; history lists them."
	msgUndoOtherFiles    message = "Change %s changed %s too, which Undo doesn't put back: only changes of pages, uploads and tasks are undone."
	msgUndoWhatFiles     message = "files"
	msgUndoWhatTaskFiles message = "a list or a task's files"
	msgUndoMovedPage     message = "Change %s moved a page: rename it back instead."
	msgUndoUpgrade       message = "Change %s re-pointed the links to the folders the upgrade moved into spaces/, which Undo doesn't put back: undone, they would lead where no page is."
	msgUndoTaskGone      message = "Change %s changed the files of a task you don't find there now (deleted, moved to another space, or not yours to see), which Undo doesn't put back."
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
	msgUndoFileUnwritable message = "%s can't be put back now (see Zonewiki's log)."
)

// Putting a page back (undoPlan.page).
const (
	msgUndoTextUnreadable message = "%s: its text before the change can't be read."
)

// Searching the pages' text (GrepPages).
const (
	msgGrepTookTooLong message = "the search took longer than %ds; try a simpler pattern"
	msgGrepTooHard     message = "the search failed: the pattern is too hard to match; try a simpler one"
	msgGrepUnlisted    message = "the search failed: the wiki's folders couldn't all be read; try again"
	// msgGrepBadPattern: the grep's own words for what is wrong with the
	// pattern (git's "-e option, '(': missing closing parenthesis", or Go
	// regexp's), passed on whole: only it knows them.
	msgGrepBadPattern message = "%s"
)

// Storing an upload (StoreUpload).
const (
	msgUploadBadName     message = "%q can't be an upload's name there"
	msgUploadUnwritable  message = "%q can't be written now (see Zonewiki's log)"
	msgUploadedMeanwhile message = "a file named %q was uploaded there meanwhile: nothing was written"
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
