package commitwords

import (
	"strings"
	"testing"
)

// hostileNames: names a writer may give a slot that look like the words
// around it, a slot, a mark, a line break or a regular expression.
var hostileNames = []string{
	"recipes", "", "%s", "a%sb", "x to #y", "#", "##x", "x\ny", "café", "Update task",
	`$1\`, " with the group dev", ": via the assistant (connection x)",
}

// TestListAndTaskSubjectsAreSpelledAsBefore: each list and task entry,
// said with any name, is byte for byte the subject its writer built by
// hand before the table (the expressions below, as they were).
func TestListAndTaskSubjectsAreSpelledAsBefore(t *testing.T) {
	for _, a := range hostileNames {
		for _, b := range hostileNames {
			for old, said := range map[string]string{
				"Create list #" + a:                                    ListCreated.Say(a),
				"Delete list #" + a:                                    ListDeleted.Say(a),
				"Share list #" + a:                                     ListShared.Say(a),
				"Share list #" + a + " with the group " + b:            ListSharedWith.Say(a, b),
				"Move list #" + a + " to " + b:                         ListMovedTo.Say(a, b),
				"Rename list #" + a + " to #" + b:                      ListRenamed.Say(a, b),
				"Change the settings of list #" + a:                    ListSettingsChanged.Say(a),
				"Change the tabs of list #" + a:                        ListTabsChanged.Say(a),
				"Change your tabs of list #" + a:                       OwnListTabsChanged.Say(a),
				"Pin list #" + a:                                       ListPinned.Say(a),
				"Pin list #" + a + " first":                            ListPinnedFirst.Say(a),
				"Unpin list #" + a:                                     ListUnpinned.Say(a),
				"Name the pins of a space's #" + a + " with its space": GeneralPinsNamed.Say(a),
				"Put the shared tasks without a list in #" + a:         GeneralFilled.Say(a),
				"Import " + a + " tasks":                               TasksImported.Say(a),
			} {
				if old != said {
					t.Errorf("said %q, was %q", said, old)
				}
			}
		}
	}
}

// TestEveryListSlotFollowsTheMark: a list's name is said right after
// ListMark in every entry, where namesList finds it.
func TestEveryListSlotFollowsTheMark(t *testing.T) {
	for _, w := range allWordings {
		parts := strings.Split(w.words, "%s")
		for i, s := range w.slots {
			if s == aList && !strings.HasSuffix(parts[i], ListMark) {
				t.Errorf("%q says a list without %q before it", w.words, ListMark)
			}
		}
	}
}

// TestOtherSubjectsAreSpelledAsBefore: the rest of Zonewiki's subjects
// (a space's end, an upload, a tag's rename, links re-pointed, the
// assistant's replace, a start's), said with any name and suffix, are
// byte for byte what their writers built by hand before the table.
func TestOtherSubjectsAreSpelledAsBefore(t *testing.T) {
	for _, a := range hostileNames {
		for _, b := range hostileNames {
			for old, said := range map[string]string{
				"Remove the space " + a + ": its pages":                SpacePagesDeleted.Say(a),
				"Remove the space " + a + ": the files no page showed": SpaceLeftRemoved.Say(a),
				"Upload " + a + b:                                             FileUploaded.Say(a) + b,
				"Rename tag #" + a + " to #" + b:                              TagRenamed.Say(a, b),
				"Merge tag #" + a + " into #" + b:                             TagMerged.Say(a, b),
				"Re-point links to " + a:                                      LinksRepointed.Say(a),
				"Replace " + a + b:                                            PagesReplaced.Say(a) + b,
				"Save " + a + " files in " + b:                                FilesSaved.Say(a, b),
				"Save " + a + " files before moving the folders into spaces/": SavedBeforeMove.Say(a),
			} {
				if old != said {
					t.Errorf("said %q, was %q", said, old)
				}
			}
		}
	}
	for old, said := range map[string]string{
		"Move pages in from another space":                              SpacePagesMovedIn.Say(),
		"Re-point links and pins to a renamed list":                     RenamedListPointed.Say(),
		"Re-point links and pins to a moved list":                       MovedListPointed.Say(),
		"Pin a new list":                                                NewListPinned.Say(),
		"Unpin a deleted list":                                          DeletedListUnpinned.Say(),
		"Add the example pages":                                         ExamplesAdded.Say(),
		"Note the format of the wiki's files":                           FormatNoted.Say(),
		"Move tasks' files to their tasks' spaces":                      TaskFilesMended.Say(),
		"Give My tasks its tabs":                                        MineTabsGiven.Say(),
		"Move the users' and the groups' folders into spaces/":          FoldersMoved.Say(),
		"Re-point links, list names and pins to the folders in spaces/": FoldersRepointed.Say(),
	} {
		if old != said {
			t.Errorf("said %q, was %q", said, old)
		}
	}
}

// SaysList: each wording that names a list, with a summary after it too;
// no other, whatever it holds.
func TestSaysListOfAListsWordings(t *testing.T) {
	for _, subject := range []string{ListCreated.Say("a"), ListRenamed.Say("a", "b"), ListSettingsChanged.Say("a") + ": why", ListMovedTo.Say("a", "dev"), GeneralFilled.Say("general")} {
		if !SaysList(subject) {
			t.Errorf("%q isn't a list's", subject)
		}
	}
	for _, subject := range []string{PageUpdated.Say("main/a") + ": for #a", TagRenamed.Say("a", "b"), ChangeUndone.Say("1234567", ListCreated.Say("a")), TaskUpdated.Say(), PinsReordered.Say()} {
		if SaysList(subject) {
			t.Errorf("%q is a list's", subject)
		}
	}
}
