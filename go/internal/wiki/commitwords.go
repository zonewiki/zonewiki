// The words of Zonewiki's own commit subjects, in one table that both
// sides use: what writes a commit says it with its entry (say), and what
// reads a commit back asks the same entry (read): a page's history names
// it by kind (VersionLabel), Changes tells a reader who doesn't see all of
// a commit Zonewiki's words for the part they see (partSaid), and an undo
// is known by its subject (UndoneSaid).
//
// An entry is its words, a %s for each slot, and what each slot holds
// (a slot): a page's or file's name, a version, a number, free text. A
// slot of a name (aName, aPhrase) is one a reader may not see the place
// of, which HideNames takes out of a subject: what such a
// reader reads instead is the entry's unseen, by slot (none: the commit's
// part they see is told by the other entries, nothing of that slot).
// How an entry reads back in a page's history is its label (none: the
// subject as written).
//
// A new wording is a new entry here, written with say and read with read;
// TestEveryCommitWordingReadsBack writes each with sample slots and reads
// it back.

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
	// aText: the rest of the subject, whatever it says (another commit's
	// subject, a list of shas).
	aText slot = `(?s:.*)`
)

// commitWord: one wording of a commit subject (the package's comment).
// Its regular expression is made of its words and slots (commitWords).
type commitWord struct {
	words  string
	slots  []slot
	label  func(m []string, e GitEntry, entries []GitEntry) string
	unseen map[int]commitWord
	re     *regexp.Regexp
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
// the commit's entry and the page's entries).
func (w commitWord) labelled(label func(m []string, e GitEntry, entries []GitEntry) string) commitWord {
	w.label = label
	return w
}

// told: w, read by a reader who doesn't see the place its slot i names as
// the entry for it.
func (w commitWord) told(i int, as commitWord) commitWord {
	unseen := map[int]commitWord{i: as}
	for j, other := range w.unseen {
		unseen[j] = other
	}
	w.unseen = unseen
	return w
}

// say: the subject of w with these slots, in order: one for each of its
// slots, or it fails as a wrong entry does (commitWords).
func (w commitWord) say(slots ...string) string {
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
	pageSaved       = commitWords("Save %s", aName).labelled(says("Edited"))
	filesSaved      = commitWords("Save %s files in %s", aCount, aName)
	pageCreated     = commitWords("Create %s", aName).labelled(says("Created"))
	pageDeleted     = commitWords("Delete %s", aName).labelled(says("Deleted"))
	initialImport   = commitWords("Initial import").labelled(says("Imported"))
	pageSetAside    = commitWords("Set aside an edit of %s", aName)
	pageReloaded    = commitWords("Reload %s", aName)
	pagesImported   = commitWords("Import %s from %s", aText, aText)
	folderMoved     = commitWords("Move %s/ to %s/", aName, aName)
	moveBroughtBack = commitWords("Restore %s from before %s", aPhrase, aSha)
	pageRenamed     = commitWords("Rename %s to %s", aName, aName).labelled(moved(
		"Renamed from “%s”", "Renamed to “%s”", "Link updated (“%s” renamed)")).
		told(0, pageMovedIn).told(1, pageMovedOut)
	notePromoted = commitWords("Promote %s to %s", aName, aName).labelled(moved(
		"Moved from Notes", "Moved to the wiki as “%s”", "Link updated (a note moved to the wiki)"))
	noteAppended = commitWords("Append %s to %s", aName, aName).labelled(moved(
		"Note appended", "Appended to “%s”", "Link updated (a note appended to a page)"))
	pageRestored = commitWords("Restore %s to %s", aName, aSha).labelled(func(m []string, _ GitEntry, entries []GitEntry) string {
		return versionOf(entries, m[1], "Restored the version of ", "Restored an older version")
	})
	changeUndone = commitWords("Undo %s: %s", aSha, aText).labelled(func(m []string, _ GitEntry, entries []GitEntry) string {
		return versionOf(entries, m[0], "Undid the change of ", "Undid a change")
	})
	changesUndone = commitWords("Undo %s changes: %s", aCount, aText).labelled(func(m []string, _ GitEntry, _ []GitEntry) string {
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
	pagesMoved   = commitWords("Move %s pages", aCount)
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
	pageSetAside, pageReloaded, pagesImported, folderMoved, moveBroughtBack,
	pageRenamed, notePromoted, noteAppended, pageRestored, changeUndone, changesUndone,
	pageMovedOut, pageMovedIn, pagesMoved, someDeleted, someCreated, someUpdated,
	tasksChanged, noneSeen,
}

// startsLike: subject starts with w's words before its first slot: a
// commit that may be of w's kind, also one written by hand.
func (w commitWord) startsLike(subject string) bool {
	return strings.HasPrefix(subject, strings.Split(w.words, "%s")[0])
}

// says: a label that is these words whatever the slots.
func says(label string) func([]string, GitEntry, []GitEntry) string {
	return func([]string, GitEntry, []GitEntry) string { return label }
}

// moved: the label of a commit that took a page (slot 0) to another
// (slot 1): to, from, beside, by the page whose history it is: the new
// one (to, %s the old name), the old one (from, %s the new name), or one
// whose link to it was changed (beside, %s the old name).
func moved(to, from, beside string) func([]string, GitEntry, []GitEntry) string {
	return func(m []string, e GitEntry, _ []GitEntry) string {
		fill := func(label, name string) string { return strings.Replace(label, "%s", name, 1) }
		switch e.Path {
		case m[1] + ".md":
			return fill(to, m[0])
		case m[0] + ".md":
			return fill(from, m[1])
		}
		return fill(beside, m[0])
	}
}

// versionOf: found and the time of the version sha (a prefix) among the
// page's entries; none when it isn't one of them.
func versionOf(entries []GitEntry, sha, found, none string) string {
	for _, old := range entries {
		if strings.HasPrefix(old.Sha, sha) {
			return found + old.Time
		}
	}
	return none
}

// PageCreatedMessage: the subject of a commit that made the page slug.
func PageCreatedMessage(slug string) string { return pageCreated.say(slug) }
