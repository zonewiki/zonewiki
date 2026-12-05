package wiki

import (
	"strings"
	"testing"

	"zonewiki/internal/taskmodel"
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
				"Create list #" + a:                                             listCreated.Say(a),
				"Delete list #" + a:                                             listDeleted.Say(a),
				"Share list #" + a:                                              listShared.Say(a),
				"Share list #" + a + " with the group " + b:                     listSharedWith.Say(a, b),
				"Move list #" + a + " to " + b:                                  listMovedTo.Say(a, b),
				"Rename list #" + a + " to #" + b:                               listRenamed.Say(a, b),
				"Change the settings of list #" + a:                             listSettingsChanged.Say(a),
				"Pin list #" + a:                                                listPinned.Say(a),
				"Pin list #" + a + " first":                                     listPinnedFirst.Say(a),
				"Unpin list #" + a:                                              listUnpinned.Say(a),
				"Restore a task moved out of #" + a:                             movedTaskRestored.Say(a),
				"Restore the list #" + a + " moved out of its space":            movedListRestored.Say(a),
				"Remove from Moved out of #" + a:                                movedOutRemoved.Say(a),
				"Remove an entry from Moved out of the space of #" + a:          movedEntryRemoved.Say(a),
				"Remove " + b + " entries from Moved out of the space of #" + a: movedEntriesRemoved.Say(b, a),
				"Name the pins of a space's #" + a + " with its space":          generalPinsNamed.Say(a),
				"Put the shared tasks without a list in #" + a:                  generalFilled.Say(a),
				"Import " + a + " tasks":                                        TasksImported.Say(a),
			} {
				if old != said {
					t.Errorf("said %q, was %q", said, old)
				}
			}
		}
	}
}

// oldStatusMessage and oldMovedMessage: StatusMessage and MovedMessage
// as they were before the table.
func oldStatusMessage(data JSONObj, st statusChange, didSkip bool) string {
	switch {
	case didSkip:
		return "Skip task"
	case data.Has("wont_do"):
		if !st.wontDo {
			return "Reopen task"
		}
		return "Close task as won't do"
	case data.Has("completed"):
		if !st.done {
			return "Uncomplete task"
		}
		return "Complete task"
	}
	return "Update task"
}

func oldMovedMessage(msg string, tasks bool) string {
	words := "Move task to another space"
	if tasks {
		words = "Move tasks to another space"
	}
	if msg == "Update task" || msg == "Update tasks" {
		return words
	}
	return words + " and " + strings.ToLower(msg[:1]) + msg[1:]
}

// TestTaskUpdateSubjectsAreSpelledAsBefore: a task's update, said in
// steps (StatusMessage, then MovedMessage when it went to another space,
// then the suffix of who wrote it), is byte for byte what it was, for
// every status asked and any suffix; the batches' words of the web
// (TasksUpdated and the rest) go through MovedMessage the same way.
func TestTaskUpdateSubjectsAreSpelledAsBefore(t *testing.T) {
	var datas []JSONObj
	for _, keys := range [][]string{nil, {"wont_do"}, {"completed"}, {"wont_do", "completed"}} {
		d := JSONObj{}
		for _, k := range keys {
			d.Set(k, true)
		}
		datas = append(datas, d)
	}
	var said []string
	for _, d := range datas {
		for _, st := range []statusChange{{}, {wontDo: true}, {done: true}, {wontDo: true, done: true}} {
			for _, skip := range []bool{false, true} {
				if got, want := StatusMessage(d, st, skip), oldStatusMessage(d, st, skip); got != want {
					t.Errorf("StatusMessage(%v, %+v, %v) = %q, was %q", d, st, skip, got, want)
				}
				said = append(said, StatusMessage(d, st, skip))
			}
		}
	}
	for _, w := range []commitWord{TasksUpdated, TasksReopened, TasksClosedWontDo, TasksCompleted} {
		said = append(said, w.Say())
	}
	for _, msg := range said {
		for _, tasks := range []bool{false, true} {
			for _, suffix := range hostileNames {
				if got, want := MovedMessage(msg, tasks)+suffix, oldMovedMessage(msg, tasks)+suffix; got != want {
					t.Errorf("MovedMessage(%q, %v)+%q = %q, was %q", msg, tasks, suffix, got, want)
				}
			}
		}
	}
}

// TestEveryListSlotFollowsTheMark: a list's name is said right after
// listMark in every entry, where namesList finds it.
func TestEveryListSlotFollowsTheMark(t *testing.T) {
	for _, w := range allWordings {
		parts := strings.Split(w.words, "%s")
		for i, s := range w.slots {
			if s == aList && !strings.HasSuffix(parts[i], listMark) {
				t.Errorf("%q says a list without %q before it", w.words, listMark)
			}
		}
	}
}

// TestSaysListCameToReadsTheSubjectsAsBefore: the subjects that tell a
// reader a list came to a place they see, as Zonewiki has written them
// (tasklists_place_test.go's fixtures), say so, and nothing else does:
// not a suffix after them, another list, another place or another verb.
func TestSaysListCameToReadsTheSubjectsAsBefore(t *testing.T) {
	dev, shared, alice := taskmodel.SpaceOwner("dev"), taskmodel.SharedOwner, taskmodel.UserOwner("alice")
	for _, c := range []struct {
		msg   string
		owner Owner
		want  bool
	}{
		{"Move list #board to the space dev", dev, true},
		{"Move list #board to the main space", shared, true},
		{"Move list #board to the main space", alice, true},
		{"Share list #board with the group dev", dev, true},
		{"Share list #board", shared, true},
		{"Share list #board", alice, false},
		{"Share list #board", dev, false},
		{"Share list #board with the group dev", shared, false},
		{"Move list #board to the space dev: via the assistant", dev, false},
		{"Move list #board to the space ops", dev, false},
		{"Move list #boards to the space dev", dev, false},
		{"Rename list #board to the space dev", dev, false},
		{"Revert \"Move list #board to the space dev\"", dev, false},
	} {
		if got := saysListCameTo(c.msg, "board", c.owner); got != c.want {
			t.Errorf("saysListCameTo(%q, board, %q) = %v, want %v", c.msg, c.owner, got, c.want)
		}
	}
	for msg, want := range map[string]bool{
		"Create list #board":                 true,
		"Rename list #old to #board":         true,
		"Move list #board-2 to dev":          false,
		"Move list #boarding to dev":         false,
		"Delete list #board, #x":             true,
		"Update notes/board":                 false,
		"Restore a task moved out of #board": true,
	} {
		if got := namesList(msg, "board"); got != want {
			t.Errorf("namesList(%q, board) = %v, want %v", msg, got, want)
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
				"Remove the space " + a + ": its pages":                spacePagesDeleted.Say(a),
				"Remove the space " + a + ": the files no page showed": spaceLeftRemoved.Say(a),
				"Upload " + a + b:                                             fileUploaded.Say(a) + b,
				"Rename tag #" + a + " to #" + b:                              tagRenamed.Say(a, b),
				"Merge tag #" + a + " into #" + b:                             tagMerged.Say(a, b),
				"Re-point links to " + a:                                      linksRepointed.Say(a),
				"Replace " + a + b:                                            PagesReplaced.Say(a) + b,
				"Save " + a + " files in " + b:                                filesSaved.Say(a, b),
				"Save " + a + " files before moving the folders into spaces/": savedBeforeMove.Say(a),
			} {
				if old != said {
					t.Errorf("said %q, was %q", said, old)
				}
			}
		}
	}
	for old, said := range map[string]string{
		"Move pages in from another space":                              spacePagesMovedIn.Say(),
		"Re-point links and pins to a renamed list":                     renamedListPointed.Say(),
		"Re-point links and pins to a moved list":                       movedListPointed.Say(),
		"Pin a new list":                                                newListPinned.Say(),
		"Unpin a deleted list":                                          deletedListUnpinned.Say(),
		"Add the example pages":                                         examplesAdded.Say(),
		"Note the format of the wiki's files":                           formatNoted.Say(),
		"Move tasks' files to their tasks' spaces":                      taskFilesMended.Say(),
		"Stop keeping Zonewiki's own files in git":                      ownFilesUntracked.Say(),
		"Move the users' and the groups' folders into spaces/":          foldersMoved.Say(),
		"Re-point links, list names and pins to the folders in spaces/": foldersRepointed.Say(),
	} {
		if old != said {
			t.Errorf("said %q, was %q", said, old)
		}
	}
}
