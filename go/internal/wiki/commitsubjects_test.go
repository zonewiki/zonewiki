package wiki

import (
	"strings"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"

	"zonewiki/internal/commitwords"
	"zonewiki/internal/taskmodel"
)

// The subjects the wiki says and reads with the commit wordings
// (go/internal/commitwords): how a page's history names them, what
// Changes tells, a task's update in steps, a list come to a place.

// TestOldSubjectsReadAsBefore: subjects written by earlier versions of
// Zonewiki (the Python one's "Initial import", the wordings unchanged
// since 2026-10-26, the undos since 2026-11-18, the rest as written) read
// in a page's history as they always did.
func TestOldSubjectsReadAsBefore(t *testing.T) {
	entries := []GitEntry{{Sha: "abc1234ffff", Time: "2026-11-01 10:00", Path: "notes/b.md"}}
	for subject, want := range map[string]string{
		"Initial import":                                      "Imported",
		"Save notes/b":                                        "Edited",
		"Update notes/b":                                      "Edited",
		"Update how to quit":                                  "Update how to quit",
		"Create notes/b":                                      "Created",
		"Delete notes/b":                                      "Deleted",
		"Rename notes/a to notes/b":                           "Renamed from “notes/a”",
		"Rename notes/b to notes/c":                           "Renamed to “notes/c”",
		"Rename notes/x to notes/y":                           "Link updated (“notes/x” renamed)",
		"Promote 2026-10-01_idea to notes/b":                  "Moved from Notes",
		"Append 2026-10-01_idea to notes/b":                   "Note appended",
		"Restore notes/b to abc1234":                          "Restored the version of 2026-11-01 10:00",
		"Restore notes/b to def5678":                          "Restored an older version",
		"Undo abc1234: Update notes/b":                        "Undid the change of 2026-11-01 10:00",
		"Undo 2 changes: abc1234 def5678":                     "Undid 2 changes",
		"Save 3 files in spaces/dev":                          "Save 3 files in spaces/dev",
		"Create task":                                         "Created",
		"Update task":                                         "Edited",
		"Delete task":                                         "Deleted",
		"Update tasks":                                        "Edited",
		"Create list #board":                                  "Create list #board",
		"Share list #board":                                   "Share list #board",
		"Move list #board to the space dev":                   "Move list #board to the space dev",
		"Rename list #board to #plans":                        "Rename list #board to #plans",
		"Move task to another space and complete task":        "Move task to another space and complete task",
		"Upload notes/a.png (MCP)":                            "Upload notes/a.png (MCP)",
		"Rename tag #a to #b":                                 "Rename tag #a to #b",
		"Merge tag #a into #b":                                "Merge tag #a into #b",
		"Remove the space dev: its pages":                     "Remove the space dev: its pages",
		"Move pages in from another space":                    "Move pages in from another space",
		"Re-point links to notes/b":                           "Re-point links to notes/b",
		`Replace "x": fix typos`:                              `Replace "x": fix typos`,
		"Note the format of the wiki's files":                 "Note the format of the wiki's files",
		"Save 3 files before moving the folders into spaces/": "Save 3 files before moving the folders into spaces/",
		"Add the example pages":                               "Add the example pages",
		"Move 32 pages":                                       "Move 32 pages",
	} {
		if got := history.VersionLabel(GitEntry{Msg: subject, Path: "notes/b.md"}, entries); got != want {
			t.Errorf("%q reads %q, want %q", subject, got, want)
		}
	}
}

// TestMovedPagesAndFilesAreSaid: what a commit says of pages and files
// moved where its reader sees, pages and files apart, as
// commitwords.PagesMoved reads it back (TestMovedPagesAndFilesReadBack).
func TestMovedPagesAndFilesAreSaid(t *testing.T) {
	for _, c := range []struct {
		pages, files int
		said         string
	}{{20, 12, "20 pages and 12 files"}, {20, 0, "20 pages"}, {0, 12, "12 files"}, {1, 1, "1 page and 1 file"}, {2, 1, "2 pages and 1 file"}} {
		if got := history.MovedSaid(c.pages, c.files); got != c.said {
			t.Errorf("movedSaid(%d, %d) = %q, want %q", c.pages, c.files, got, c.said)
		}
	}
}

// hostileNames: names a writer may give a slot that look like the words
// around it, a slot, a mark, a line break or a regular expression.
var hostileNames = []string{
	"recipes", "", "%s", "a%sb", "x to #y", "#", "##x", "x\ny", "café", "Update task",
	`$1\`, " with the group dev", ": via the assistant (connection x)",
}

// oldStatusMessage and oldMovedMessage: tasklogic.StatusMessage and tasklogic.MovedMessage
// as they were before the table.
func oldStatusMessage(data JSONObj, st tasklogic.StatusChange, didSkip bool) string {
	switch {
	case didSkip:
		return "Skip task"
	case data.Has("wont_do"):
		if !st.WontDo {
			return "Reopen task"
		}
		return "Close task as won't do"
	case data.Has("completed"):
		if !st.Done {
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
// steps (tasklogic.StatusMessage, then tasklogic.MovedMessage when it went to another space,
// then the suffix of who wrote it), is byte for byte what it was, for
// every status asked and any suffix; the batches' words of the web
// (commitwords.TasksUpdated and the rest) go through tasklogic.MovedMessage the same way.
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
		for _, st := range []tasklogic.StatusChange{{}, {WontDo: true}, {Done: true}, {WontDo: true, Done: true}} {
			for _, skip := range []bool{false, true} {
				if got, want := tasklogic.StatusMessage(d, st, skip), oldStatusMessage(d, st, skip); got != want {
					t.Errorf("StatusMessage(%v, %+v, %v) = %q, was %q", d, st, skip, got, want)
				}
				said = append(said, tasklogic.StatusMessage(d, st, skip))
			}
		}
	}
	for _, w := range []commitwords.Word{commitwords.TasksUpdated, commitwords.TasksReopened, commitwords.TasksClosedWontDo, commitwords.TasksCompleted} {
		said = append(said, w.Say())
	}
	for _, msg := range said {
		for _, tasks := range []bool{false, true} {
			for _, suffix := range hostileNames {
				if got, want := tasklogic.MovedMessage(msg, tasks)+suffix, oldMovedMessage(msg, tasks)+suffix; got != want {
					t.Errorf("MovedMessage(%q, %v)+%q = %q, was %q", msg, tasks, suffix, got, want)
				}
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
	shed := taskmodel.PrivateSpaceOwner("alice", "shed")
	for _, c := range []struct {
		msg   string
		owner Owner
		want  bool
	}{
		{"Move list #board to the space dev", dev, true},
		{"Move list #board to the main space", shared, true},
		{"Move list #board to the main space", alice, true},
		{"Move list #board to the private space shed", shed, true}, // Make private
		{"Move list #board to the main space", shed, false},
		{"Move list #board to the private space shed", alice, false},
		{"Move list #board to the private space garden", shed, false},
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
	// Make private's list moves (carryList) say the private space by its name.
	if got := commitwords.ListMovedTo.Say("board", tasksyntax.PlaceWords(shed).String()); got != "Move list #board to the private space shed" {
		t.Errorf("a move into a private space says %q", got)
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
