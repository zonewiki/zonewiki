package wiki

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// sampleSlots: a value of each kind of slot, as a writer fills it.
var sampleSlots = map[slot]string{
	aName:     "notes/plan",
	aPhrase:   "recipes/",
	aSha:      "abc1234",
	aCount:    "3",
	someMoves: "20 pages and 1 file",
	aKind:     "pages",
	aText:     "Update notes/plan",
	aList:     "recipes",
}

// allWordings: every entry of both tables.
var allWordings = slices.Concat(commitWordings, saidWordings)

// TestEveryCommitWordingReadsBack: every entry, written with sample
// slots, is read back by itself with the same slots, and by no other
// entry of its table, so what writes a subject and what reads it agree.
func TestEveryCommitWordingReadsBack(t *testing.T) {
	for _, w := range allWordings {
		table := commitWordings
		if !slices.ContainsFunc(commitWordings, func(c commitWord) bool { return c.words == w.words }) {
			table = saidWordings
		}
		var slots []string
		for _, s := range w.slots {
			slots = append(slots, sampleSlots[s])
		}
		subject := w.Say(slots...)
		if got := w.read(subject); !slices.Equal(got, slots) {
			t.Errorf("%q reads back as %q, want %q", subject, got, slots)
		}
		for _, other := range table {
			if other.words != w.words && other.read(subject) != nil {
				t.Errorf("%q is read by %q too", subject, other.words)
			}
		}
	}
}

// TestASubjectSaidWithTheWrongSlotsFails: a writer that gives an entry
// fewer or more slots than its words have fails at once, as a wrong entry
// does at load, rather than writing a subject no reader reads back.
func TestASubjectSaidWithTheWrongSlotsFails(t *testing.T) {
	for _, slots := range [][]string{{"plans"}, {"plans", "plans2", "extra"}} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("pageRenamed.Say(%q) didn't fail", slots)
				}
			}()
			pageRenamed.Say(slots...)
		}()
	}
}

// TestEveryCommitWordingIsInTheTable: each entry made in commitwords.go
// is in commitWordings or saidWordings, once.
func TestEveryCommitWordingIsInTheTable(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "commitwords.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	made := 0
	ast.Inspect(f, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "commitWords" {
				made++
			}
		}
		return true
	})
	seen := map[string]bool{}
	for _, w := range allWordings {
		if seen[w.words] {
			t.Errorf("%q is in the tables twice", w.words)
		}
		seen[w.words] = true
	}
	if made != len(seen) {
		t.Errorf("commitwords.go makes %d entries, the tables hold %d", made, len(seen))
	}
}

// TestCommitsAreReadOnlyThroughTheTable: the readers of commit subjects
// (a page's history, Changes, what a reader is told of a list) have no
// pattern of their own: no regular expression, and no text that begins as
// an entry's words do.
func TestCommitsAreReadOnlyThroughTheTable(t *testing.T) {
	for _, file := range []string{"versions.go", "changes.go", "access.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			if imp.Path.Value == `"regexp"` {
				t.Errorf("%s reads with regexp: a commit wording goes in commitwords.go", file)
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, _ := strconv.Unquote(lit.Value)
			for _, w := range allWordings {
				if start := strings.Split(w.words, "%s")[0]; len(start) > 4 && strings.HasPrefix(s, start) {
					t.Errorf("%s spells %q, the words of the entry %q: Say or read it", file, s, w.words)
				}
			}
			return true
		})
	}
}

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
		if got := VersionLabel(GitEntry{Msg: subject, Path: "notes/b.md"}, entries); got != want {
			t.Errorf("%q reads %q, want %q", subject, got, want)
		}
	}
}

// TestMovedPagesAndFilesReadBack: what a commit says of pages and files
// moved where its reader sees, pages and files apart, reads back as that
// entry, and so does the count of before, of pages and files together.
func TestMovedPagesAndFilesReadBack(t *testing.T) {
	for _, c := range []struct {
		pages, files int
		said         string
	}{{20, 12, "20 pages and 12 files"}, {20, 0, "20 pages"}, {0, 12, "12 files"}, {1, 1, "1 page and 1 file"}, {2, 1, "2 pages and 1 file"}} {
		if got := movedSaid(c.pages, c.files); got != c.said {
			t.Errorf("movedSaid(%d, %d) = %q, want %q", c.pages, c.files, got, c.said)
		}
		if got := pagesMoved.read("Move " + c.said); !slices.Equal(got, []string{c.said}) {
			t.Errorf("%q reads back as %q", "Move "+c.said, got)
		}
	}
	if got := pagesMoved.read("Move 32 pages"); !slices.Equal(got, []string{"32 pages"}) {
		t.Errorf("an older subject reads back as %q", got)
	}
}
