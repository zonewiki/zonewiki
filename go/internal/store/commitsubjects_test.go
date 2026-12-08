package store

import (
	"testing"
	"zonewiki/internal/history"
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
