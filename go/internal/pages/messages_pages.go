// Messages of the pages: page operations (pageops*.go), imports,
// places' folders, the search, uploads, room and the example pages, in
// the order of their calls.

package pages

import "zonewiki/internal/access"

// Deleting a page (DeletePageOp).
const (
	msgPageHomeNotDeleted message = "%s is the home page; it can't be deleted"
)

// Putting a page back to a version (RestorePageOp).
const (
	// MsgPageNoHistory: a wiki that keeps no history asked for some of it. Open
	// to content, whose undo says it.
	//
	//zone:door content
	MsgPageNoHistory        message = "There is no history: this wiki keeps no versions of its pages."
	msgPageVersionHasNoText message = "Version %s of %s has no text (the page was deleted then); pick the version before it."
	msgPageAlreadyVersion   message = "%s already reads as version %s."
)

// Writing pages (WritePagesOp).
const (
	msgPageExists     message = "A page named %q already exists"
	msgPageNamedTwice message = "“%s” is named twice"
	msgPageFileInWay  message = "“%s”: a file is where a folder on its way would be"
	msgPageIsLink     message = "“%s”: a link is where its file would be, and Zonewiki follows no links"
	msgPageNameLong   message = "“%s”: the name is too long for a file"
	// MsgPageChangedMeanwhile: a page changed between its read and the
	// write (storage.ErrChanged).
	// Open to content for its undo and tag rename.
	//
	//zone:door content
	MsgPageChangedMeanwhile message = "Nothing was written: “%s” was changed meanwhile. Open it again and write again."
	// MsgTasksChangedMeanwhile: a tag's rename or an undo whose task
	// file changed between its read and its write (taskfiles.ErrChanged,
	// storage.ErrChanged), the file not named.
	// Open to content for its undo and tag rename.
	//
	//zone:door content
	MsgTasksChangedMeanwhile message = "Nothing was written: the tasks were changed meanwhile. Try again."
	// msgPageChangedCallAgain: the same, said to an assistant
	// (replace_in_pages).
	msgPageChangedCallAgain message = "Nothing was written: “%s” was changed meanwhile. Read it again and call again."
	// msgPagesReplacedInPart: a replace over several spaces refused in
	// one after the spaces before it landed (ReplacePagesOp): those
	// replaced and committed, the rest not written, and why.
	msgPagesReplacedInPart message = "Replaced in %s and committed there; in %s nothing was written: %s"
	// msgPageSetAsideNotReloaded: Set aside's text committed, the page
	// changed before it was put back (SetAsideOp's second write).
	msgPageSetAsideNotReloaded message = "Your text is set aside in the history of “%s”, but the page was changed meanwhile and was not reloaded. Open it again."
	// msgPageAtBanner: why a clash's Reload theirs or Keep mine was refused
	// (atBanner), and what its user can do there: a section's banner has no
	// Merge by hand.
	msgPageAtBanner message = "%s Copy your text, or press Merge by hand where the banner offers it."
	// msgPageSendHash: why a save that doesn't rest on the page's text (a
	// script's, with no hash) was refused (WriteDraft), and how it goes on.
	msgPageSendHash message = "%s To save over the text you read, send its hash as file_hash."
	// msgPageCopyVersion: why a restore was refused (restoreText), and how the old
	// text comes back all the same: a save rests on the text it replaces.
	msgPageCopyVersion message = "%s To bring it back all the same, copy the old version's text from History into the editor."
)

// A page that isn't there, or not one the user sees.
const (
	msgNoPage = access.MsgNoPage
)

// Pointing a link at another page (RelinkOp).
const (
	msgPageNotLookedFor message = "“%s” isn't a page of the name “%s” was looking for"
)

// Pointing a page's links (pointLinksOp).
const (
	msgPageNoLinkTo     message = "“%s” has no link to “%s”"
	msgPageTopLinkStays message = "“%s” links to “%s” by its full name, so to that page on purpose: the link stays as it is"
)

// Renaming a page (CheckRename).
const (
	msgPageHomeNotRenamed message = "%s is the home page; it can't be renamed"
	msgPageAlreadyCalled  message = "The page is already called %s"
)

// Where a page may go (CheckTarget).
const (
	msgPageFolderNotYours message = "“%s”: %s"
)

// A folder that isn't the user's, the part after its name (NotYoursFolder):
// one sentence for a place they aren't in, true whether it is a space's,
// another user's, their own private space a connection wasn't given, or
// no place at all (design 6e-probe); or what is no one's by its name alone
// (KeptNowhere): a path in no space's folder.
const (
	msgFolderNotYours  message = "that folder is in no space of yours"
	msgFolderOfNoSpace message = "that folder is in no space's: pages are kept in main/, a space's folder or a user's under ~/"
)

// Moving a folder (CheckFolderMove).
const (
	msgFolderAlreadyCalled message = "The folder is already called %s"
	msgFolderIntoItself    message = "%s/ can't move into a folder inside itself"
	msgFolderSpaceTop      message = "Nothing was moved: %s/ is a space's own folder, or holds spaces, and isn't moved: move the folders in it"
	msgFolderNoName        message = "Nothing was moved: give the name of the folder the pages are to go to"
	msgFolderOnlyHome      message = "Nothing was moved: %s holds no page but its home"
	msgNoFolder            message = "No folder %q"
	msgFolderMoveNotYours  message = "Nothing was moved: %s/ holds pages that aren't yours to move, or they would land on a guide you may not change, in a space you aren't in, or in a folder that is in no space. Move the pages one by one."
	// msgFolderGuideByToken: an assistant's move of a folder with a shared
	// guide that isn't one it makes (guideCarried): the folder, the guide.
	msgFolderGuideByToken   message = "Nothing was moved: %s/ holds a guide (%s). An assistant moves a guide only with its folder, within one space, to a folder where nothing is yet. Any other move of it an owner makes in the browser: Move folder… on the folder's page."
	msgFolderMoveCantBePage message = "Nothing was moved: %s can't be a page (a folder on the way is a link, or a name the files can't have)"
	msgFolderMovePagesExist message = "These pages already exist, so nothing was moved: %s"
	msgFolderMoveUnread     message = "Nothing was moved: %s/ holds a page that couldn't be read. Try again later, or move the pages one by one."
	msgFolderNothingMoved   message = "Nothing was moved: %s"
	// msgSpaceEmptied: all of a private space's pages moved
	// (EmptiedSpaceSaid); msgSpaceEmptiedHome: but its untouched home.
	msgSpaceEmptied     message = "The private space the pages came from is still there, with its task lists, its history and any file no page shows: Close… under Settings › Spaces closes it when you no longer need it."
	msgSpaceEmptiedHome message = "The private space the pages came from is still there, with its home page as Zonewiki wrote it, its task lists, its history and any file no page shows: Close… under Settings › Spaces closes it when you no longer need it."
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
	// MsgTagRenameWhich: a tag's rename that names no tag. Open to
	// content, whose tag rename says it.
	//
	//zone:door content
	MsgTagRenameWhich message = "Which tag? The name is empty"
	// MsgTagRenameNewEmpty: a tag's rename to no name. Open to
	// content, whose tag rename says it.
	//
	//zone:door content
	MsgTagRenameNewEmpty message = "The new name is empty"
	// MsgTagRenameBadName: a tag's rename to what no tag may be called. Open to
	// content, whose tag rename says it.
	//
	//zone:door content
	MsgTagRenameBadName message = "A tag's name can't contain [ ] , | = or a line break, nor end in a backslash"
	// MsgTagRenameNoTag: a tag's rename where its user sees none of it. Open to
	// content, whose tag rename says it.
	//
	//zone:door content
	MsgTagRenameNoTag message = "There is no such tag: no task, page or filter tab you see has it"
	// MsgTagRenameMerges: a tag's rename to one in use, asked first. Open to
	// content, whose tag rename says it.
	//
	//zone:door content
	MsgTagRenameMerges message = "#%s is already in use. Renaming #%s to it merges the two: their tasks then carry one tag."
	// MsgTagRenameUnchanged: a tag's rename to the name it has. Open to
	// content, whose tag rename says it.
	//
	//zone:door content
	MsgTagRenameUnchanged message = "The tag is already called #%s"
	// All a rename would change, of what the user sees, is only theirs to read;
	// and a rename that left some such (content's tagRename.Kept, said by
	// TagRenamedInPartSaid). Neither counts or names any. Of the tabs and
	// tags of new tasks left (SettingsKept) the number is said.
	// Open to content, whose tag rename says it.
	//
	//zone:door content
	MsgTagRenameReadOnly message = "The tag can't be renamed: all it would change is in tasks, pages and tabs you can read but not change"
	msgTagRenamedKept    message = "Tasks or pages you can read but not change keep the old tag"
	msgTagRenamedTabKept message = "1 filter tab or setting for new tasks keeps the old tag: you can't change it, or the new name doesn't fit there"
	msgTagRenamedTabs    message = "%d filter tabs or settings for new tasks keep the old tag: you can't change them, or the new name doesn't fit there"
	// A rename across stores made in some of them only (content's
	// tagRename.InPart, said by TagRenamedInPartSaid). The second
	// rename asks to merge the two where a task has the new tag by then.
	msgTagRenamedInPartUncommitted message = "It is renamed in some spaces only, as what was written in one couldn't be committed: the others keep the old tag. Commit it there first (Commit All in Uncommitted Changes), then rename the tag again, and merge the two if asked"
	msgTagRenamedInPartChanged     message = "It is renamed in some spaces only, as a page or task was changed meanwhile: the others keep the old tag. Rename it again, and merge the two if asked"
	msgTagRenamedInPartFailed      message = "It is renamed in some spaces only, as a write failed: the others keep the old tag. Rename it again, and merge the two if asked"
)

// What is in both places where a move across spaces stopped (taskfiles.InBoth's
// lead: movedAcross): its old name and its new, or words for one its user
// doesn't see.
const (
	msgPageInBoth   message = "Moved only in part: the page is at both %s and %s"
	msgFolderInBoth message = "Moved only in part: the folder's pages may be at both %s and %s"
	// msgNoteInBoth: a second append isn't refused, as a second move is.
	msgNoteInBoth message = "Appended only in part: the note is still at %s, its text in a section of %s too"
)

// The folder an import goes into (CheckImportFolder).
const (
	msgImportFolderBadName message = "%q can't be a folder's name: name one like my-notes or projects/my-notes"
	msgImportFolderIsPlace message = "“%s” holds the place's other pages: import into a new folder inside it"
	msgImportFolderExists  message = "A folder named “%s” is there already: import into a new one, so nothing clashes"
	// msgImportFolderNoSpace: the folder is in no space's store, so the
	// imported pages' links can't be written from it (importFrom).
	msgImportFolderNoSpace message = "Nothing was imported: “%s” is in no space, so its pages' links would lead nowhere"
)

// Writing what is imported (ImportOp).
const (
	msgImportNothing           message = "There is nothing to import"
	msgImportPageOutside       message = "Nothing was imported: “%s” isn't in %s/"
	msgImportBadUploadName     message = "Nothing was imported: %q can't be an upload's name there"
	msgImportUploadedMeanwhile message = "Nothing was imported: a file named %q was uploaded there meanwhile. Import again."
	msgImportUploadUnwritable  message = "Nothing was imported: %q can't be written now (see Zonewiki's log)"
	// msgImportNoHomeLink: the home page can't link the import's index
	// (importLink): one of them is in no space.
	msgImportNoHomeLink message = "Nothing was imported: the home page “%s” can't link “%s”"
	// msgImportChangedMeanwhile: a page the import replaces changed
	// between its look and the write (storage.ErrChanged).
	msgImportChangedMeanwhile message = "Nothing was imported: “%s” was changed meanwhile. Import again."
	msgImportNoSuchFile       message = "Nothing was imported: %q is no file of what was imported"
)

// Undoing changes (UndoChangesOp).
const (
	// MsgUndoHowMany: an undo refused that names no change, or more than
	// UndoMost. Open to content, whose undo says it.
	//
	//zone:door content
	MsgUndoHowMany message = "Name one change to undo, or up to %d"
)

// A change to undo (UndoRefusal).
const (
	msgUndoNoChange      message = "No change %q; history lists them."
	msgUndoAddSpace      message = "Change %q names no space: add the space, as history lists it."
	msgUndoOtherFiles    message = "Change %s changed %s too, which Undo doesn't put back: only changes of pages, uploads and tasks are undone."
	msgUndoWhatFiles     message = "files"
	msgUndoWhatTaskFiles message = "a list or a task's files"
	// MsgUndoMovedPage: an undo refused, its change a page's move.
	// Open to content's tests, which compare it.
	//
	//zone:door content_test
	MsgUndoMovedPage   message = "Change %s moved a page: rename it back instead."
	msgUndoMovedFolder message = "Change %s moved the pages of a folder: move them back instead."
	msgUndoMovedList   message = "Change %s moved a list: move it back instead."
	// Said of parts that put no whole page, folder or list there
	// (movedPartRefusal), so never with msgUndoStillThere. The page a note was
	// appended to, or whose links were re-pointed, holds more than what came.
	msgUndoNoteAppended message = "Change %s appended a note to a page: move its text from the page back into a note instead."
	msgUndoListPointed  message = "Change %s re-pointed links to a moved list: edit the pages instead."
	msgUndoListDeleted  message = "Change %s deleted a list and moved its tasks: make it again and move them back instead."
	// msgUndoTasks: any part that holds task files alone. A move of tasks and
	// a change of several where they lie are marked and said alike, so the
	// words are true of both, and never say to delete one.
	msgUndoTasks message = "Change %s moved or changed tasks: move or change them back instead."
	// msgUndoStillThere: one of the three moves above (%s), where the move may
	// have stopped with both copies left. "All that was moved": half a folder's
	// old place isn't the whole, and who doesn't see that place doesn't find it
	// there, so neither is told to delete the only copy. "Of each page or task":
	// a folder moved into one that was there holds others' pages too. "Compare":
	// either copy may have been written on since.
	msgUndoStillThere     message = "%s If you still find all that was moved at its old place too, compare the two copies of each page or task and delete only the one you don't want instead."
	msgUndoMarkUnreadable message = "Change %s is one part of a change made in several places, and which one can't be read: Undo doesn't take it back alone."
	msgUndoTaskGone       message = "Change %s changed the files of a task you don't find there now (deleted, moved to another space, or not yours to see), which Undo doesn't put back."
	// MsgUndoTooOld: an undo refused, its change further back than Undo looks.
	// Open to content's tests, which compare it.
	//
	//zone:door content_test
	MsgUndoTooOld message = "Change %s is older than %s latest %d changes, too far back for Undo: a page's History restores any of its versions."
)

// What undoing would do (planUndo).
const (
	// MsgUndoAlreadyPagesAndTasks: an undo of pages and tasks that would change
	// nothing. Open to content, whose undo says it.
	//
	//zone:door content
	MsgUndoAlreadyPagesAndTasks message = "The pages and tasks already are as they were before."
	// MsgUndoAlreadyPages: an undo of pages alone that would change nothing.
	// Open to content, whose undo says it.
	//
	//zone:door content
	MsgUndoAlreadyPages message = "The pages already are as they were before."
	msgUndoSpacesApart  message = "These changes are in more than one space: undo the changes of each space by themselves."
)

// Putting a file back (UndoPlan.File).
const (
	msgUndoNotAnUpload message = "%s can't be put back: it is no file of its folder's uploads now."
	// MsgUndoChangedSince: an undo refused, a file changed after what it is to
	// undo. Open to content, whose undo says it.
	//
	//zone:door content
	MsgUndoChangedSince    message = "%s was changed again since: undoing would take that along. Its history has every version."
	msgUndoHistoryLost     message = "%s: its history doesn't hold these changes anymore."
	msgUndoFileUncommitted message = "%s was changed on disk and that isn't committed yet: undoing would take that along."
	msgUndoIgnored         message = "%s holds a text git ignores (.gitignore), so it is in no version: undoing would write over it. To keep that text, move it away first; else delete it."
	// MsgUndoPageUncommitted: an undo refused, a page holding text not in the
	// history yet. Open to content's tests, which compare it.
	//
	//zone:door content_test
	MsgUndoPageUncommitted message = "%s has changes not committed yet: commit them first (or undo them in its editor)."
)

// Putting an upload back (UndoPlan.upload).
const (
	// MsgUndoFileUnreadable: an undo refused, a file's text before the change
	// not read. Open to content, whose undo says it.
	//
	//zone:door content
	MsgUndoFileUnreadable message = "%s: the file before the change can't be read."
	msgUndoFileUnwritable message = "%s can't be put back now (see Zonewiki's log)."
)

// Putting a page back (UndoPlan.page).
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
	// msgUploadOverIgnored: why an upload doesn't replace a file git takes
	// nothing of (replaceRefused), and the way on.
	msgUploadOverIgnored message = "%s Upload the file under another name: both are kept then."
	msgUploadTaskGone    message = "The task was moved or deleted meanwhile, so the file wasn't uploaded. Add it again."
)

// msgNameUnusable: a typed page's or folder's name that slugs to nothing
// (NameUnusable); msgNameUnusableUsers: one led by "~" that is in no
// user's space.
const (
	msgNameUnusable      message = "%q can't be a page's or folder's name: name one like my-notes or projects/my-notes"
	msgNameUnusableUsers message = "%q can't be a page's or folder's name: a user's own pages are kept under ~/, as in ~/alice/home/my-notes"
)

// msgSharesUnread: a move refused, as the share links, which might show its
// pages to strangers where they go, can't be told (sharesGained): their file
// unreadable, or a sweep of it not written.
const msgSharesUnread message = "It can't be told whether strangers would read it there, as the share links in .zone/share-links can't be read or brought up to date: nothing was moved. Ask an admin of this wiki: Zonewiki's log says why, and what mends it."

// Making a share link (MakeShareOp).
const (
	msgShareGuide      message = "A guide is for who writes here, so no share link shows it."
	msgShareWholeSpace message = "No share link shows a whole space. Share a page or a folder in it."
	msgShareHidden     message = "This page isn't for sharing (its tags or the settings say so), so no share link shows it."
	msgShareNoPage     message = "There is no page in %s that a share link could show."
	msgShareNotThere   message = "No share link shows this: it isn't a page or a folder of a space."
	msgShareDays       message = "A share link holds for 7, 30 or 90 days."
	msgShareChanged    message = "No link was made: your account or this space was changed at the same time. Try again."
	msgShareFull       message = "This space has 50 open share links, the most it may have. Revoke one first."
)

// A change of a guide an assistant proposed (ProposeGuideOp), and what it is
// answered with in the browser (ConfirmGuideOp, DismissGuideOp).
const (
	msgGuideProposalTooLarge  message = "Nothing was proposed: %s may have at most %s before and after a change that is to be confirmed in the browser."
	msgGuideProposalNoText    message = "Nothing was proposed: %s holds bytes that are no text (UTF-8), before or after the change, so not all of it could be shown to who confirms it."
	msgGuideProposalUnread    message = "Nothing was proposed: a change of %s proposed before couldn't be read. It has to be dismissed first, in the browser, by %s."
	msgGuideProposalsFull     message = "Nothing was proposed: %d changes of guides already wait for this user, as many as may. Some have to be confirmed or dismissed first, in the browser."
	msgGuideProposalOther     message = "Nothing was proposed: a change of %s waits, another guide than %s, whose name differs in upper and lower case alone: only one of the two can have a change that waits. That one has to be confirmed or dismissed first, in the browser, by %s."
	msgGuideProposalPageLarge message = "Nothing was written: %s is over %s by now, too large to be compared with the change proposed to it. Dismiss the change."
	msgGuideProposalGone      message = "Nothing was done: this proposal no longer waits. It was confirmed, dismissed, or replaced by a newer one."
	msgGuideProposalThere     message = "%s already reads as this change proposes."
	msgGuideProposalChanged   message = "Nothing was written: %s was changed since this change of it was proposed. Dismiss it, and have it proposed again."
	msgGuideProposalNotTheirs message = "Nothing was written: %s, whose assistant proposed this change, may not change %s any more. Dismiss it."
)
