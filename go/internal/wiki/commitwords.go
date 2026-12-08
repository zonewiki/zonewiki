// The words of Zonewiki's own commit subjects, in one table that both
// sides use: what writes a commit says it with its entry (Say), and what
// reads a commit back asks the same entry (read): a page's history names
// it by kind (VersionLabel), Changes tells a reader who doesn't see all of
// a commit Zonewiki's words for the part they see (partSaid), an undo is
// known by its subject (UndoneSaid), and a list's move or share into a
// place a reader sees is told them as Zonewiki wrote it (saysListCameTo).
//
// An entry is its words, a %s for each slot, and what each slot holds
// (a slot): a page's or file's name, a version, a number, free text. A
// slot of a name (aName, aPhrase) is one a reader may not see the place
// of, which HideNames takes out of a subject: such a reader is told the
// part of the commit they see in the words of other entries (partSaid).
// How an entry reads back in a page's history is its label (none: the
// subject as written).
//
// A new wording is a new entry here, in commitWordings when a page's
// history reads it, else in saidWordings; written with Say and read with
// read. TestEveryCommitWordingReadsBack writes each with sample slots and
// reads it back; TestCommitSubjectsAreSaidWithTheTable finds a writer that
// says a subject of its own words.

package wiki

import (
	"regexp"
	"strconv"
	"strings"
)

// slot: what a slot of a commit wording holds, as the regular expression
// that reads it back.
type slot string

const (
	// aName: a page's name (without .md) or a file's path, as the history
	// reads one: one word; a name with a space in it reads as written.
	aName slot = `\S+`
	// aPhrase: a page's or folder's name, or several, in words that are
	// told but not read back by kind ("Moved “recipes/” out of this space").
	aPhrase slot = `.+`
	// aSha: a version, as a commit's short or full sha.
	aSha slot = `[0-9a-f]{7,40}`
	// aCount: how many.
	aCount slot = `\d+`
	// aKind: what a count is of.
	aKind slot = `pages|files`
	// someMoves: how many pages and files moved, a zero part left out,
	// one singular ("20 pages and 1 file", "12 files"; movedSaid); older
	// subjects counted pages and files together as pages ("Move 32
	// pages"), which read alike.
	someMoves slot = `\d+ pages?(?: and \d+ files?)?|\d+ files?`
	// aText: the rest of the subject, whatever it says (another commit's
	// subject, a list of shas).
	aText slot = `(?s:.*)`
)

// commitWord: one wording of a commit subject (the package's comment).
// Its regular expression is made of its words and slots (commitWords).
type commitWord struct {
	words string
	slots []slot
	label func(m []string, path string, timeOf func(sha string) (string, bool)) string
	re    *regexp.Regexp
}

// commitWords: the entry of these words and slots, read back whole.
func commitWords(words string, slots ...slot) commitWord {
	parts := strings.Split(words, "%s")
	if len(parts) != len(slots)+1 {
		panic("commit wording " + words + ": a slot for each %s")
	}
	expr := "^" + regexp.QuoteMeta(parts[0])
	for i, s := range slots {
		expr += "(" + string(s) + ")" + regexp.QuoteMeta(parts[i+1])
	}
	return commitWord{words: words, slots: slots, re: regexp.MustCompile(expr + "$")}
}

// labelled: w, which a page's history names label (its matched slots,
// the page's path at the commit, and the time of a version of the page).
func (w commitWord) labelled(label func(m []string, path string, timeOf func(sha string) (string, bool)) string) commitWord {
	w.label = label
	return w
}

// Say: the subject of w with these slots, in order: one for each of its
// slots, or it fails as a wrong entry does (commitWords).
func (w commitWord) Say(slots ...string) string {
	if len(slots) != len(w.slots) {
		panic("commit wording " + w.words + ": said with " + strconv.Itoa(len(slots)) + " slots")
	}
	parts := strings.Split(w.words, "%s")
	var b strings.Builder
	for i, p := range parts {
		b.WriteString(p)
		if i < len(slots) {
			b.WriteString(slots[i])
		}
	}
	return b.String()
}

// read: the slots of subject, a commit's first line, when it is in w's
// words; nil when it isn't.
func (w commitWord) read(subject string) []string {
	if m := w.re.FindStringSubmatch(subject); m != nil {
		return m[1:]
	}
	return nil
}

// The wordings of a page's commits, as the page operations write them.
var (
	pageUpdated = commitWords("Update %s", aName).labelled(says("Edited"))
	// pageSaved: text not in git yet committed first by whoever wrote it.
	pageSaved     = commitWords("Save %s", aName).labelled(says("Edited"))
	filesSaved    = commitWords("Save %s files in %s", aCount, aName)
	pageCreated   = commitWords("Create %s", aName).labelled(says("Created"))
	pageDeleted   = commitWords("Delete %s", aName).labelled(says("Deleted"))
	initialImport = commitWords("Initial import").labelled(says("Imported"))
	pageSetAside  = commitWords("Set aside an edit of %s", aName)
	pageReloaded  = commitWords("Reload %s", aName)
	pagesImported = commitWords("Import %s from %s", aText, aText)
	folderMoved   = commitWords("Move %s/ to %s/", aName, aName)
	// pageRenamed: to a reader who sees one end alone, a page moved in
	// (pageMovedIn) or out (pageMovedOut) of their sight.
	pageRenamed = commitWords("Rename %s to %s", aName, aName).labelled(moved(
		"Renamed from “%s”", "Renamed to “%s”", "Link updated (“%s” renamed)"))
	notePromoted = commitWords("Promote %s to %s", aName, aName).labelled(moved(
		"Moved from Notes", "Moved to the wiki as “%s”", "Link updated (a note moved to the wiki)"))
	noteAppended = commitWords("Append %s to %s", aName, aName).labelled(moved(
		"Note appended", "Appended to “%s”", "Link updated (a note appended to a page)"))
	pageRestored = commitWords("Restore %s to %s", aName, aSha).labelled(func(m []string, _ string, timeOf func(string) (string, bool)) string {
		return versionOf(timeOf, m[1], "Restored the version of ", "Restored an older version")
	})
	changeUndone = commitWords("Undo %s: %s", aSha, aText).labelled(func(m []string, _ string, timeOf func(string) (string, bool)) string {
		return versionOf(timeOf, m[0], "Undid the change of ", "Undid a change")
	})
	changesUndone = commitWords("Undo %s changes: %s", aCount, aText).labelled(func(m []string, _ string, _ func(string) (string, bool)) string {
		return "Undid " + m[0] + " changes"
	})
)

// movedInMessage: what a commit says of a page it added where its reader
// sees, when it deleted one where they don't: it moved in from another
// space (partSaid).
const movedInMessage = "Moved in from another space"

// The wordings Changes tells a commit in to a reader who doesn't see all
// of it (partSaid): a page moved out of their sight (a folder's pages,
// with its "/") or into it, several pages renamed, deleted, created or
// changed, tasks changed, nothing they see.
var (
	pageMovedOut = commitWords("Moved “%s” out of this space", aPhrase)
	pageMovedIn  = commitWords(movedInMessage)
	pagesMoved   = commitWords("Move %s", someMoves)
	someDeleted  = commitWords("Delete %s %s", aCount, aKind)
	someCreated  = commitWords("Create %s %s", aCount, aKind)
	someUpdated  = commitWords("Update %s %s", aCount, aKind)
	tasksChanged = commitWords("Change tasks")
	noneSeen     = commitWords("Change files you don't see")
)

// commitWordings: every entry, in the order a subject is read: the first
// whose words it is.
var commitWordings = []commitWord{
	pageUpdated, pageSaved, filesSaved, pageCreated, pageDeleted, initialImport,
	pageSetAside, pageReloaded, pagesImported, folderMoved,
	pageRenamed, notePromoted, noteAppended, pageRestored, changeUndone, changesUndone,
	pageMovedOut, pageMovedIn, pagesMoved, someDeleted, someCreated, someUpdated,
	tasksChanged, noneSeen,
}

// aList: a list's name, one word (CleanList), as a commit names it right
// after listMark; read as aName is, spelled apart so that each is a slot
// of its own (a list's name has no "/").
const aList slot = `[^\s]+`

// listMark: what a commit's words put before a list's name ("#recipes"),
// where namesList finds it.
const listMark = "#"

// The wordings of a list's commits (tasklists.go, listrename.go,
// tasksetup.go). Those that tell a reader the list came to a
// place they see are listMovedTo, listShared and listSharedWith
// (saysListCameTo).
var (
	listCreated         = commitWords("Create list #%s", aList)
	listDeleted         = commitWords("Delete list #%s", aList)
	listShared          = commitWords("Share list #%s", aList)
	listSharedWith      = commitWords("Share list #%s with the group %s", aList, aName)
	listMovedTo         = commitWords("Move list #%s to %s", aList, aPhrase)
	listRenamed         = commitWords("Rename list #%s to #%s", aList, aList)
	listSettingsChanged = commitWords("Change the settings of list #%s", aList)
	mySettingsChanged   = commitWords("Change the settings of My tasks")
	listPinned          = commitWords("Pin list #%s", aList)
	listPinnedFirst     = commitWords("Pin list #%s first", aList)
	listUnpinned        = commitWords("Unpin list #%s", aList)
	pinsReordered       = commitWords("Reorder the pinned lists")
	generalPinsNamed    = commitWords("Name the pins of a space's #%s with its space", aList)
	generalFilled       = commitWords("Put the shared tasks without a list in #%s", aList)
)

// The wordings of a task's commits written in this package: a task's
// update by what it changed (StatusMessage), a move to another space with
// it (MovedMessage), the task files rewritten at start (ArchiveOldClosed).
var (
	taskUpdated        = commitWords("Update task")
	taskSkipped        = commitWords("Skip task")
	taskReopened       = commitWords("Reopen task")
	taskClosedWontDo   = commitWords("Close task as won't do")
	taskUncompleted    = commitWords("Uncomplete task")
	taskCompleted      = commitWords("Complete task")
	taskMoved          = commitWords("Move task to another space")
	tasksMoved         = commitWords("Move tasks to another space")
	taskMovedAnd       = commitWords("Move task to another space and %s", aText)
	tasksMovedAnd      = commitWords("Move tasks to another space and %s", aText)
	tasksArchived      = commitWords("Archive closed tasks")
	taskFilesRewritten = commitWords("Write the task files in Zonewiki's format")
)

// The wordings of a task's commits that the web and the assistant's doors
// write, each with Say (plus their suffix: who wrote it through what).
var (
	TaskCreated        = commitWords("Create task")
	TaskCommented      = commitWords("Comment on task")
	TaskDeleted        = commitWords("Delete task")
	TasksDeleted       = commitWords("Delete tasks")
	TasksTagged        = commitWords("Tag tasks")
	TaskCommentEdited  = commitWords("Edit task comment")
	TaskCommentDeleted = commitWords("Delete task comment")
	TasksRestored      = commitWords("Restore tasks")
	TasksImported      = commitWords("Import %s tasks", aCount)
	TasksReopened      = commitWords("Reopen tasks")
	TasksClosedWontDo  = commitWords("Close tasks as won't do")
	TasksCompleted     = commitWords("Complete tasks")
	TasksUpdated       = commitWords("Update tasks")
	TasksReordered     = commitWords("Reorder tasks")
	MyTasksReordered   = commitWords("Reorder My tasks")
	AllSettingsChanged = commitWords("Change the settings of All tasks")

	// TasksUncommittedSaved: a task file's change whose commit failed,
	// committed on its own before the next write to that file (catchUpTasks).
	TasksUncommittedSaved = commitWords("Save tasks not committed before")
)

// The wordings of the rest of Zonewiki's commits, which a page's history
// tells as written: a space's end (EndSpaceOp), an upload (with its
// suffix), a tag's rename, the links and pins re-pointed beside a write
// (commitApart), the assistant's replace, what a start mends or notes, the
// move into spaces/ and the saves before it (saveUncommitted).
var (
	spacePagesDeleted   = commitWords("Remove the space %s: its pages", aName)
	spaceLeftRemoved    = commitWords("Remove the space %s: the files no page showed", aName)
	spacePagesMovedIn   = commitWords("Move pages in from another space")
	fileUploaded        = commitWords("Upload %s", aName)
	tagRenamed          = commitWords("Rename tag #%s to #%s", aName, aName)
	tagMerged           = commitWords("Merge tag #%s into #%s", aName, aName)
	linksRepointed      = commitWords("Re-point links to %s", aPhrase)
	renamedListPointed  = commitWords("Re-point links and pins to a renamed list")
	movedListPointed    = commitWords("Re-point links and pins to a moved list")
	privateListsPointed = commitWords("Re-point embeds to your own lists before making the space %s", aName)
	newListPinned       = commitWords("Pin a new list")
	deletedListUnpinned = commitWords("Unpin a deleted list")
	PagesReplaced       = commitWords("Replace %s", aText)
	examplesAdded       = commitWords("Add the example pages")
	formatNoted         = commitWords("Note the format of the wiki's files")
	taskFilesMended     = commitWords("Move tasks' files to their tasks' spaces")
	ownFilesUntracked   = commitWords("Stop keeping Zonewiki's own files in git")
	foldersMoved        = commitWords("Move the users' and the groups' folders into spaces/")
	foldersRepointed    = commitWords("Re-point links, list names and pins to the folders in spaces/")
	savedBeforeMove     = commitWords("Save %s files before moving the folders into spaces/", aCount)
)

// saidWordings: the entries of commits no page's history reads by kind
// (of lists, tasks and the rest), written with Say. They are not in
// commitWordings, the order a page's subject is read in: "Update task" is
// a page's edit there, as it always was.
var saidWordings = []commitWord{
	listCreated, listDeleted, listShared, listSharedWith, listMovedTo, listRenamed,
	listSettingsChanged, mySettingsChanged, listPinned, listPinnedFirst, listUnpinned,
	pinsReordered, generalPinsNamed, generalFilled,
	taskUpdated, taskSkipped, taskReopened, taskClosedWontDo, taskUncompleted, taskCompleted,
	taskMoved, tasksMoved, taskMovedAnd, tasksMovedAnd, tasksArchived, taskFilesRewritten,
	TaskCreated, TaskCommented, TaskDeleted, TasksDeleted, TasksTagged, TaskCommentEdited,
	TaskCommentDeleted, TasksRestored, TasksImported, TasksReopened, TasksClosedWontDo,
	TasksCompleted, TasksUpdated, TasksUncommittedSaved, TasksReordered, MyTasksReordered, AllSettingsChanged,
	spacePagesDeleted, spaceLeftRemoved, spacePagesMovedIn, fileUploaded, tagRenamed, tagMerged,
	linksRepointed, renamedListPointed, movedListPointed, privateListsPointed, newListPinned, deletedListUnpinned,
	PagesReplaced, examplesAdded, formatNoted, taskFilesMended, ownFilesUntracked,
	foldersMoved, foldersRepointed, savedBeforeMove,
}

// startsLike: subject starts with w's words before its first slot: a
// commit that may be of w's kind, also one written by hand.
func (w commitWord) startsLike(subject string) bool {
	return strings.HasPrefix(subject, strings.Split(w.words, "%s")[0])
}

// says: a label that is these words whatever the slots.
func says(label string) func([]string, string, func(string) (string, bool)) string {
	return func([]string, string, func(string) (string, bool)) string { return label }
}

// moved: the label of a commit that took a page (slot 0) to another
// (slot 1): to, from, beside, by the page whose history it is: the new
// one (to, %s the old name), the old one (from, %s the new name), or one
// whose link to it was changed (beside, %s the old name).
func moved(to, from, beside string) func([]string, string, func(string) (string, bool)) string {
	return func(m []string, path string, _ func(string) (string, bool)) string {
		fill := func(label, name string) string { return strings.Replace(label, "%s", name, 1) }
		switch path {
		case m[1] + ".md":
			return fill(to, m[0])
		case m[0] + ".md":
			return fill(from, m[1])
		}
		return fill(beside, m[0])
	}
}

// versionOf: found and the time of the version sha (a prefix) of the
// page (timeOf); none when it isn't one of its versions.
func versionOf(timeOf func(sha string) (string, bool), sha, found, none string) string {
	if t, ok := timeOf(sha); ok {
		return found + t
	}
	return none
}

// historyLabel: what a page's history names a commit of subject by kind
// (the label of the first entry of commitWordings whose words it is),
// given the page's path at the commit and the time of a version of the
// page by its sha (a prefix); false for a subject no label names.
func historyLabel(subject, path string, timeOf func(sha string) (string, bool)) (string, bool) {
	for _, w := range commitWordings {
		if w.label == nil {
			continue
		}
		if m := w.read(subject); m != nil {
			return w.label(m, path, timeOf), true
		}
	}
	return "", false
}

// PageCreatedMessage: the subject of a commit that made the page slug.
func PageCreatedMessage(slug string) string { return pageCreated.Say(slug) }
