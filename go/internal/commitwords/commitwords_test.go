package commitwords

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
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
// entry of its table, so what writes a subject and what reads it agree;
// its start tells it with more after it too, not with words before it.
func TestEveryCommitWordingReadsBack(t *testing.T) {
	for _, w := range allWordings {
		table := commitWordings
		if !slices.ContainsFunc(commitWordings, func(c Word) bool { return c.words == w.words }) {
			table = saidWordings
		}
		var slots []string
		for _, s := range w.slots {
			slots = append(slots, sampleSlots[s])
		}
		subject := w.Words(slots...)
		if got := w.read(subject); !slices.Equal(got, slots) {
			t.Errorf("%q reads back as %q, want %q", subject, got, slots)
		}
		if !w.StartsLike(subject+", by hand") || w.StartsLike("By hand: "+subject) {
			t.Errorf("%q isn't told by its start alone", subject)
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
					t.Errorf("PageRenamed.Say(%q) didn't fail", slots)
				}
			}()
			PageRenamed.Say(slots...)
		}()
	}
}

// TestEveryCommitWordingIsInTheTable: each entry the package makes, in
// any file but a test's, is in commitWordings or saidWordings, once.
func TestEveryCommitWordingIsInTheTable(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	made := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "commitWords" {
					made++
				}
			}
			return true
		})
	}
	seen := map[string]bool{}
	for _, w := range allWordings {
		if seen[w.words] {
			t.Errorf("%q is in the tables twice", w.words)
		}
		seen[w.words] = true
	}
	if made != len(seen) {
		t.Errorf("the package makes %d entries, the tables hold %d", made, len(seen))
	}
}

// TestMovedPagesAndFilesReadBack: what a commit says of pages and files
// moved where its reader sees, pages and files apart (movedSaid in package
// wiki), reads back as that entry, and so does the count of before, of
// pages and files together.
func TestMovedPagesAndFilesReadBack(t *testing.T) {
	for _, said := range []string{"20 pages and 12 files", "20 pages", "12 files", "1 page and 1 file", "2 pages and 1 file"} {
		if got := PagesMoved.read("Move " + said); !slices.Equal(got, []string{said}) {
			t.Errorf("%q reads back as %q", "Move "+said, got)
		}
	}
	if got := PagesMoved.read("Move 32 pages"); !slices.Equal(got, []string{"32 pages"}) {
		t.Errorf("an older subject reads back as %q", got)
	}
}

// A version a store other than git names (the SQLite store's decimal ids,
// short ones too) fills a version's slot as a git sha does: a restore and
// an undo read back with their labels, the version's time found by its id.
func TestAStoresDecimalVersionReadsBack(t *testing.T) {
	timeOf := func(sha string) (string, bool) { return "at " + sha, sha == "12" }
	for subject, want := range map[string]string{
		"Restore notes/a to 12": "Restored the version of at 12",
		"Restore notes/a to 3":  "Restored an older version",
		"Undo 12: Edit a":       "",
	} {
		label, ok := HistoryLabel(subject, "notes/a.md", timeOf)
		if !ok || want != "" && label != want {
			t.Errorf("HistoryLabel(%q) = %q, %v; want %q", subject, label, ok, want)
		}
	}
	for _, subject := range []string{"Restore notes/a to 012", "Restore notes/a to 0", "Undo -1: x"} {
		if label, ok := HistoryLabel(subject, "notes/a.md", timeOf); ok && strings.HasPrefix(label, "Restored") {
			t.Errorf("HistoryLabel(%q) read %q: no store names such a version", subject, label)
		}
	}
}

// TestAMoveAcrossStoresReadsBack: the parts of a move to another store's
// space read back with their own entries and labels, a folder's never as
// a page's; a page's history labels each as written for it, and the
// subjects of before that begin alike as before.
func TestAMoveAcrossStoresReadsBack(t *testing.T) {
	for subject, want := range map[string]string{
		"Move the page dev/plan to another space":             "Moved to another space",
		"Move the page main/plan in from another space":       MovedInMessage,
		"Move the folder dev/recipes/ to another space":       "",
		"Move the folder main/recipes/ in from another space": "",
		"Move task to another space":                          "",
		"Move tasks to another space":                         "",
		"Move pages in from another space":                    "",
		"Move recipes/ to another space":                      "",
	} {
		label, ok := HistoryLabel(subject, "dev/plan.md", nil)
		if label != want || ok != (want != "") {
			t.Errorf("HistoryLabel(%q) = %q, %v; want %q", subject, label, ok, want)
		}
	}
	if got := FolderMovedAway.read(FolderMovedAway.Words("dev/recipes")); !slices.Equal(got, []string{"dev/recipes"}) {
		t.Errorf("a folder's part reads back as %q", got)
	}
	if PageMovedAway.read(FolderMovedAway.Words("dev/recipes")) != nil || PageMovedHere.read(FolderMovedHere.Words("dev/recipes")) != nil {
		t.Error("a folder's part is read as a page's")
	}
	if LinksRepointed.read(MovedLinksPointed.Words()) != nil || SpacePagesDeleted.read(SpacePagesMovedOut.Words("dev")) != nil {
		t.Error("a part across stores is read as naming what the old entry names")
	}
}

// MovedAcrossRest: what follows a move part's words, a summary and marks
// after them kept; a message in other words is none.
func TestMovedAcrossRest(t *testing.T) {
	for _, c := range []struct {
		msg, rest string
		ok        bool
	}{
		{PageMovedAway.Words("main/a"), "", true},
		{PageMovedHere.Words("dev/a") + ": tidy (MCP)\n\nZone-Move: 0123456789abcdef", ": tidy (MCP)\n\nZone-Move: 0123456789abcdef", true},
		{FolderMovedAway.Words("main/f") + "\n\nZone-Move: 0123456789abcdef", "\n\nZone-Move: 0123456789abcdef", true},
		{FolderMovedHere.Words("dev/f"), "", true},
		{PageRenamed.Words("main/a", "dev/a"), "", false},
		{"Fix: " + PageMovedAway.Words("main/a"), "", false},
	} {
		if rest, ok := MovedAcrossRest(c.msg); rest != c.rest || ok != c.ok {
			t.Errorf("MovedAcrossRest(%q) = %q, %v; want %q, %v", c.msg, rest, ok, c.rest, c.ok)
		}
	}
}
