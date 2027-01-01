// Package commitwords is the words of Zonewiki's own commit subjects, in
// one table that both sides use: what writes a commit says it with its
// entry (Say), and what reads a commit back asks the same entry (read,
// StartsLike, HistoryLabel). In package wiki, a page's history names it by
// kind (VersionLabel), Changes tells a reader who doesn't see all of a
// commit Zonewiki's words for the part they see (partSaid), an undo is
// known by its subject (UndoneSaid), and a list's move or share into a
// place a reader sees is told them as Zonewiki wrote it (saysListCameTo).
// Pure functions on strings, nothing of the wiki's types.
//
// An entry is its words, a %s for each slot, and what each slot holds
// (a slot): a page's or file's name, a version, a number, free text. A
// slot of a name (aName, aPhrase) is one a reader may not see the place
// of, which the wiki's HideCommitNames takes out of a subject: such a reader is told the
// part of the commit they see in the words of other entries (the wiki's partSaid).
// How an entry reads back in a page's history is its label (none: the
// subject as written).
//
// A new wording is a new entry here, in commitWordings when a page's
// history reads it, else in saidWordings; written with Say and read with
// read. TestEveryCommitWordingReadsBack writes each with sample slots and
// reads it back; TestSubjectsAreSaid (package main) finds a writer that
// says a subject of its own words.
package commitwords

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
	// aSha: a version, as its store names it: a commit's short or full
	// sha, or the SQLite store's decimal id (no leading 0).
	aSha slot = `[0-9a-f]{7,40}|[1-9][0-9]{0,18}`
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

// Word: one wording of a commit subject (the package's comment).
// Its regular expression is made of its words and slots (commitWords).
type Word struct {
	words string
	slots []slot
	label func(m []string, path string, timeOf func(sha string) (string, bool)) string
	re    *regexp.Regexp
}

// commitWords: the entry of these words and slots, read back whole.
func commitWords(words string, slots ...slot) Word {
	parts := strings.Split(words, "%s")
	if len(parts) != len(slots)+1 {
		panic("commit wording " + words + ": a slot for each %s")
	}
	expr := "^" + regexp.QuoteMeta(parts[0])
	for i, s := range slots {
		expr += "(" + string(s) + ")" + regexp.QuoteMeta(parts[i+1])
	}
	return Word{words: words, slots: slots, re: regexp.MustCompile(expr + "$")}
}

// labelled: w, which a page's history names label (its matched slots,
// the page's path at the commit, and the time of a version of the page).
func (w Word) labelled(label func(m []string, path string, timeOf func(sha string) (string, bool)) string) Word {
	w.label = label
	return w
}

// Subject: a commit's message, or a part of one put on its end (who wrote
// it through what: a suffix), said with this table's words. What reads a
// commit back holds a string: git hands over any text. The compiler
// refuses a string for one, TestSubjectsAreSaid a constant or a conversion
// outside the functions it lists.
type Subject string

// Say: the subject of w with these slots (Words), for a commit.
func (w Word) Say(slots ...string) Subject { return Subject(w.Words(slots...)) }

// Words: w's words with these slots, in order, for a reader or to compare
// with a commit read back: one for each of its slots, or it fails as a
// wrong entry does (commitWords).
func (w Word) Words(slots ...string) string {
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
func (w Word) read(subject string) []string {
	if m := w.re.FindStringSubmatch(subject); m != nil {
		return m[1:]
	}
	return nil
}

// The wordings of a page's commits, as the page operations write them.
var (
	PageUpdated = commitWords("Update %s", aName).labelled(says("Edited"))
	// PageSaved: text not in git yet committed first by whoever wrote it.
	PageSaved   = commitWords("Save %s", aName).labelled(says("Edited"))
	FilesSaved  = commitWords("Save %s files in %s", aCount, aName)
	PageCreated = commitWords("Create %s", aName).labelled(says("Created"))
	// AsProposed, AsProposedText: on the end of PageUpdated or PageCreated,
	// whose assistant proposed the change of a guide that the
	// commit's author confirmed, and the summary it gave. In words, not by
	// the Assistant trailer: the commit is the author's own.
	AsProposed     = commitWords(" as the assistant of %s proposed", aName)
	AsProposedText = commitWords(" as the assistant of %s proposed: %s", aName, aText)
	PageDeleted    = commitWords("Delete %s", aName).labelled(says("Deleted"))
	InitialImport  = commitWords("Initial import").labelled(says("Imported"))
	PageSetAside   = commitWords("Set aside an edit of %s", aName)
	PageReloaded   = commitWords("Reload %s", aName)
	PagesImported  = commitWords("Import %s from %s", aText, aText)
	FolderMoved    = commitWords("Move %s/ to %s/", aName, aName)
	// PageRenamed: to a reader who sees one end alone, a page moved in
	// (PageMovedIn) or out (PageMovedOut) of their sight.
	PageRenamed = commitWords("Rename %s to %s", aName, aName).labelled(moved(
		"Renamed from “%s”", "Renamed to “%s”", "Link updated (“%s” renamed)"))
	NotePromoted = commitWords("Promote %s to %s", aName, aName).labelled(moved(
		"Moved from Notes", "Moved to the wiki as “%s”", "Link updated (a note moved to the wiki)"))
	NoteAppended = commitWords("Append %s to %s", aName, aName).labelled(moved(
		"Note appended", "Appended to “%s”", "Link updated (a note appended to a page)"))
	PageRestored = commitWords("Restore %s to %s", aName, aSha).labelled(func(m []string, _ string, timeOf func(string) (string, bool)) string {
		return versionOf(timeOf, m[1], "Restored the version of ", "Restored an older version")
	})
	ChangeUndone = commitWords("Undo %s: %s", aSha, aText).labelled(func(m []string, _ string, timeOf func(string) (string, bool)) string {
		return versionOf(timeOf, m[0], "Undid the change of ", "Undid a change")
	})
	ChangesUndone = commitWords("Undo %s changes: %s", aCount, aText).labelled(func(m []string, _ string, _ func(string) (string, bool)) string {
		return "Undid " + m[0] + " changes"
	})
	// OthersUndone: the part of an undo of several spaces' changes, as 0.10
	// made one, in a store none of whose changes it undid: read in the
	// histories, no longer said.
	OthersUndone = commitWords("Undo changes made in other spaces").labelled(says("Undid changes"))
	// PageMovedAway, PageMovedHere: the two parts of a page's move to
	// another space whose store isn't the one it left (a landing across
	// stores), each said in its own store and naming the page by its name
	// there alone: a commit names only rels of the store it lands in
	// (where both names lie in one store, PageRenamed is said). "the
	// page": "Move %s to another space" would read the subjects of
	// before as one ("Move task to another space", SpacePagesMovedIn's
	// "Move pages in from another space").
	PageMovedAway = commitWords("Move the page %s to another space", aName).labelled(says("Moved to another space"))
	PageMovedHere = commitWords("Move the page %s in from another space", aName).labelled(says(MovedInMessage))
	// FolderMovedAway, FolderMovedHere: a folder's parts of such a move,
	// as PageMovedAway's (where both lie in one store, FolderMoved).
	FolderMovedAway = commitWords("Move the folder %s/ to another space", aName)
	FolderMovedHere = commitWords("Move the folder %s/ in from another space", aName)
	// NoteAppendedHere, NoteAppendedAway: the two parts of a note's
	// append to a page kept in another store, as PageMovedAway's: the
	// page's store names the page alone, never the note; the note's store
	// names the note alone, never the page (where both lie in one store,
	// NoteAppended). Not of MovedAcrossRest's: an append pairs no
	// names (its sequence's Pairs are none), so no reader is told it in
	// the other side's words, and Here's name, last, would take a
	// summary's ":" in.
	NoteAppendedHere = commitWords("Append a note to %s", aName).labelled(says("Note appended"))
	NoteAppendedAway = commitWords("Append the note %s to a page of another space", aName).labelled(says("Appended to a page of another space"))
)

// MovedAcrossRest: what message says after the words of a part of a
// move across stores it starts with (PageMovedAway, PageMovedHere,
// FolderMovedAway, FolderMovedHere: the summary and marks a writer put
// after them), and true; false for a message that starts otherwise.
func MovedAcrossRest(message string) (string, bool) {
	for _, lead := range movedAcrossLeads {
		if loc := lead.FindStringIndex(message); loc != nil {
			return message[loc[1]:], true
		}
	}
	return "", false
}

// movedAcrossLeads: the four wordings MovedAcrossRest reads, each as the
// start of a message.
var movedAcrossLeads = func() []*regexp.Regexp {
	var leads []*regexp.Regexp
	for _, w := range []Word{PageMovedAway, PageMovedHere, FolderMovedAway, FolderMovedHere} {
		leads = append(leads, regexp.MustCompile(strings.TrimSuffix(w.re.String(), "$")))
	}
	return leads
}()

// MovedInMessage: what a commit says of a page it added where its reader
// sees, when it deleted one where they don't: it moved in from another
// space (partSaid).
const MovedInMessage = "Moved in from another space"

// The wordings Changes tells a commit in to a reader who doesn't see all
// of it (partSaid): a page moved out of their sight (a folder's pages,
// with its "/") or into it, several pages renamed, deleted, created or
// changed, tasks changed, nothing they see.
var (
	PageMovedOut = commitWords("Moved “%s” out of this space", aPhrase)
	PageMovedIn  = commitWords(MovedInMessage)
	// PageMovedTo, PageMovedFrom: a page's move across stores to a reader
	// who sees both sides, in the row of the store it left (the new name)
	// and of the one it came to (the old name); words made when read,
	// from the move's pairing, that no commit holds.
	PageMovedTo   = commitWords("Moved to “%s”", aName).labelled(itself("Moved to “%s”"))
	PageMovedFrom = commitWords("Moved from “%s”", aName).labelled(itself("Moved from “%s”"))
	PagesMoved    = commitWords("Move %s", someMoves)
	SomeDeleted   = commitWords("Delete %s %s", aCount, aKind)
	SomeCreated   = commitWords("Create %s %s", aCount, aKind)
	SomeUpdated   = commitWords("Update %s %s", aCount, aKind)
	TasksChanged  = commitWords("Change tasks")
	NoneSeen      = commitWords("Change files you don't see")
	// OthersErased: a version that changed a space deleted for good too,
	// in place of its message, which may tell of that space.
	OthersErased = commitWords("Change files").labelled(says("Changed"))
)

// commitWordings: every entry, in the order a subject is read: the first
// whose words it is.
var commitWordings = []Word{
	PageUpdated, PageSaved, FilesSaved, PageCreated, PageDeleted, InitialImport,
	PageSetAside, PageReloaded, PagesImported, FolderMoved,
	PageRenamed, NotePromoted, NoteAppendedHere, NoteAppendedAway, NoteAppended, PageRestored, ChangeUndone, ChangesUndone, OthersUndone,
	PageMovedAway, PageMovedHere, FolderMovedAway, FolderMovedHere, PageMovedOut, PageMovedIn, PageMovedTo, PageMovedFrom, PagesMoved, SomeDeleted, SomeCreated, SomeUpdated,
	TasksChanged, NoneSeen, OthersErased,
}

// aList: a list's name, one word (CleanList), as a commit names it right
// after ListMark; read as aName is, spelled apart so that each is a slot
// of its own (a list's name has no "/").
const aList slot = `[^\s]+`

// ListMark: what a commit's words put before a list's name ("#recipes"),
// where namesList finds it.
const ListMark = "#"

// The wordings of a list's commits (tasklists.go, listviews.go, listmove.go,
// listrename.go, tasksetup.go). Those that tell a reader the list came to a
// place they see are ListMovedTo, ListShared and ListSharedWith
// (saysListCameTo), in the place's own store also where the list came
// from another (ListMovedAway is said in that one: no reader of it is
// told the list came).
var (
	ListCreated    = commitWords("Create list #%s", aList)
	ListDeleted    = commitWords("Delete list #%s", aList)
	ListShared     = commitWords("Share list #%s", aList)
	ListSharedWith = commitWords("Share list #%s with the group %s", aList, aName)
	ListMovedTo    = commitWords("Move list #%s to %s", aList, aPhrase)
	// ListMovedAway: the part, in the store it leaves, of a list's move
	// or share to a place kept in another store (a landing across
	// stores), naming neither that place nor its group; the part in the
	// place's own store says the op's words (ListMovedTo, ListShared,
	// ListSharedWith), which name only that place.
	ListMovedAway        = commitWords("Move list #%s out to another space", aList)
	ListRenamed          = commitWords("Rename list #%s to #%s", aList, aList)
	ListSettingsChanged  = commitWords("Change the settings of list #%s", aList)
	ListTabsChanged      = commitWords("Change the tabs of list #%s", aList)
	OwnListTabsChanged   = commitWords("Change your tabs of list #%s", aList)
	MySettingsChanged    = commitWords("Change the settings of My tasks")
	MyTabsChanged        = commitWords("Change the tabs of My tasks")
	InboxSettingsChanged = commitWords("Change the settings of the Inbox")
	InboxTabsChanged     = commitWords("Change the tabs of the Inbox")
	AllTabsChanged       = commitWords("Change the tabs of All tasks")
	OwnAllTabsChanged    = commitWords("Change your tabs of All tasks")
	ListPinned           = commitWords("Pin list #%s", aList)
	ListPinnedFirst      = commitWords("Pin list #%s first", aList)
	ListUnpinned         = commitWords("Unpin list #%s", aList)
	ListUnassignedShown  = commitWords("Show the unassigned tasks of list #%s in My tasks", aList)
	ListUnassignedHidden = commitWords("Hide the unassigned tasks of list #%s from My tasks", aList)
	AllTasksShown        = commitWords("Show All tasks in the sidebar")
	AllTasksHidden       = commitWords("Hide All tasks from the sidebar")
	PinsReordered        = commitWords("Reorder the pinned lists")
	GeneralPinsNamed     = commitWords("Name the pins of a space's #%s with its space", aList)
	GeneralFilled        = commitWords("Put the shared tasks without a list in #%s", aList)
)

// The wordings of a task's commits written in this package: a task's
// update by what it changed (tasklogic.StatusMessage), a move to another space with
// it (tasklogic.MovedMessage), the task files rewritten at start (ArchiveOldClosed).
var (
	TaskUpdated        = commitWords("Update task")
	TaskSkipped        = commitWords("Skip task")
	TaskReopened       = commitWords("Reopen task")
	TaskClosedWontDo   = commitWords("Close task as won't do")
	TaskUncompleted    = commitWords("Uncomplete task")
	TaskCompleted      = commitWords("Complete task")
	TaskMoved          = commitWords("Move task to another space")
	TasksMoved         = commitWords("Move tasks to another space")
	TaskMovedAnd       = commitWords("Move task to another space and %s", aText)
	TasksMovedAnd      = commitWords("Move tasks to another space and %s", aText)
	TasksArchived      = commitWords("Archive closed tasks")
	TaskFilesRewritten = commitWords("Write the task files in Zonewiki's format")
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
	TasksImported      = commitWords("Import %s tasks", aCount)
	TasksReopened      = commitWords("Reopen tasks")
	TasksClosedWontDo  = commitWords("Close tasks as won't do")
	TasksCompleted     = commitWords("Complete tasks")
	TasksUpdated       = commitWords("Update tasks")
	TasksReordered     = commitWords("Reorder tasks")
	MyTasksReordered   = commitWords("Reorder My tasks")
	AllSettingsChanged = commitWords("Change the settings of All tasks")

	// TasksUncommittedSaved: a task file's change whose commit failed,
	// committed on its own before the next write to that file (CatchUpTasks).
	TasksUncommittedSaved = commitWords("Save tasks not committed before")
)

// The wordings of the rest of Zonewiki's commits, which a page's history
// tells as written: a space's end (EndSpaceOp), an upload (with its
// suffix), a tag's rename, the links and pins re-pointed beside a write
// (LandApart), the assistant's replace, what a start mends or notes, the
// move into spaces/ and the saves before it (saveUncommitted).
var (
	SpacePagesDeleted = commitWords("Remove the space %s: its pages", aName)
	SpaceLeftRemoved  = commitWords("Remove the space %s: the files no page showed", aName)
	SpacePagesMovedIn = commitWords("Move pages in from another space")
	// SpacePagesMovedOut: a space's end whose pages moved to a space of
	// another store, said in the space's own (the other's part says
	// SpacePagesMovedIn).
	SpacePagesMovedOut = commitWords("Remove the space %s: its pages moved to another space", aName)
	FileUploaded       = commitWords("Upload %s", aName)
	TagRenamed         = commitWords("Rename tag #%s to #%s", aName, aName)
	TagMerged          = commitWords("Merge tag #%s into #%s", aName, aName)
	LinksRepointed     = commitWords("Re-point links to %s", aPhrase)
	// MovedLinksPointed: LinksRepointed where the pages went to another
	// store than the links' (or where the store can't be told), which
	// names nothing there ("the": LinksRepointed would read "Re-point
	// links to a moved page" as naming one).
	MovedLinksPointed = commitWords("Re-point the links to a moved page")
	// LinkedTo, LinkedToOtherSpace: the action of the relink's ChangePageOp
	// (pointLinksOp), which puts the page's name after it: LinkedTo names
	// the page linked to where it lies in the page's store, else
	// LinkedToOtherSpace names nothing.
	LinkedTo            = commitWords("Link to %s on", aName)
	LinkedToOtherSpace  = commitWords("Link to a page of another space on")
	RenamedListPointed  = commitWords("Re-point links and pins to a renamed list")
	MovedListPointed    = commitWords("Re-point links and pins to a moved list")
	PrivateListsPointed = commitWords("Re-point embeds to your own lists before making the space %s", aName)
	NewListPinned       = commitWords("Pin a new list")
	DeletedListUnpinned = commitWords("Unpin a deleted list")
	PagesReplaced       = commitWords("Replace %s", aText)
	ExamplesAdded       = commitWords("Add the example pages")
	FormatNoted         = commitWords("Note the format of the wiki's files")
	FoldersMoved        = commitWords("Move the users' and the groups' folders into spaces/")
	FoldersRepointed    = commitWords("Re-point links, list names and pins to the folders in spaces/")
	SavedBeforeMove     = commitWords("Save %s files before moving the folders into spaces/", aCount)
	// SpaceHistoryStarted: the first commit of each space's repository that
	// Zonewiki makes, its space's key in a
	// trailer (history.SpaceTrailerKey), so that no two repos share a sha;
	// SpaceAdopted: Zonewiki's commit on the history of a folder zonewiki
	// space adopt makes a space (design-8 A6), its key in the same trailer.
	SpaceHistoryStarted = commitWords("Start this space's history")
	SpaceAdopted        = commitWords("Adopt this folder as a space")
	// SavedRepaired: a start's commit of what was saved and lost its commit
	// in a power cut; it names nothing, and not who saved it.
	SavedRepaired = commitWords("Repaired after a power cut")
)

// saidWordings: the entries of commits no page's history reads by kind
// (of lists, tasks and the rest), written with Say. They are not in
// commitWordings, the order a page's subject is read in: "Update task" is
// a page's edit there, as it always was.
var saidWordings = []Word{
	ListCreated, ListDeleted, ListShared, ListSharedWith, ListMovedTo, ListMovedAway, ListRenamed,
	ListSettingsChanged, ListTabsChanged, OwnListTabsChanged, MySettingsChanged, MyTabsChanged, InboxSettingsChanged, InboxTabsChanged, AllTabsChanged, OwnAllTabsChanged, ListPinned, ListPinnedFirst, ListUnpinned,
	ListUnassignedShown, ListUnassignedHidden,
	AllTasksShown, AllTasksHidden, PinsReordered, GeneralPinsNamed, GeneralFilled,
	TaskUpdated, TaskSkipped, TaskReopened, TaskClosedWontDo, TaskUncompleted, TaskCompleted,
	TaskMoved, TasksMoved, TaskMovedAnd, TasksMovedAnd, TasksArchived, TaskFilesRewritten,
	TaskCreated, TaskCommented, TaskDeleted, TasksDeleted, TasksTagged, TaskCommentEdited,
	TaskCommentDeleted, TasksImported, TasksReopened, TasksClosedWontDo,
	TasksCompleted, TasksUpdated, TasksUncommittedSaved, TasksReordered, MyTasksReordered, AllSettingsChanged,
	SpacePagesDeleted, SpaceLeftRemoved, SpacePagesMovedIn, SpacePagesMovedOut, FileUploaded, TagRenamed, TagMerged,
	LinksRepointed, MovedLinksPointed, LinkedTo, LinkedToOtherSpace, RenamedListPointed, MovedListPointed, PrivateListsPointed, NewListPinned, DeletedListUnpinned,
	PagesReplaced, ExamplesAdded, FormatNoted, AsProposed, AsProposedText,
	FoldersMoved, FoldersRepointed, SavedBeforeMove, SpaceHistoryStarted, SpaceAdopted, SavedRepaired,
}

// StartsLike: subject starts with w's words before its first slot: a
// commit that may be of w's kind, also one written by hand.
func (w Word) StartsLike(subject string) bool {
	return strings.HasPrefix(subject, strings.Split(w.words, "%s")[0])
}

// says: a label that is these words whatever the slots.
func says(label string) func([]string, string, func(string) (string, bool)) string {
	return func([]string, string, func(string) (string, bool)) string { return label }
}

// itself: the label of a commit whose words, of one name (slot 0), are
// its label too.
func itself(label string) func([]string, string, func(string) (string, bool)) string {
	return func(m []string, _ string, _ func(string) (string, bool)) string {
		return strings.Replace(label, "%s", m[0], 1)
	}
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

// HistoryLabel: what a page's history names a commit of subject by kind
// (the label of the first entry of commitWordings whose words it is),
// given the page's path at the commit and the time of a version of the
// page by its sha (a prefix); false for a subject no label names.
func HistoryLabel(subject, path string, timeOf func(sha string) (string, bool)) (string, bool) {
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
