package people

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"zonewiki/internal/place"
)

// A space's file says listed = yes or no, absent no; any other value
// makes it a file that can't be read, so never listed; the main space is
// never listed, whatever its file says.
func TestTheListedKeyIsRead(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, text   string
		listed, read bool
	}{
		{"recipes", "members = bob:owns\nlisted = yes\n", true, true},
		{"recipes", "members = bob:owns\nlisted = no\n", false, true},
		{"recipes", "members = bob:owns\n", false, true},
		{"recipes", "members = bob:owns\nlisted = often\n", false, false},
		{place.MainSpaceFile, "members = everyone\nlisted = yes\n", false, true},
	} {
		sp := ParseSpace(c.name, c.text)
		if sp.Listed != c.listed || (sp.Broken == "") != c.read {
			t.Errorf("%s %q: listed %v, broken %q", c.name, c.text, sp.Listed, sp.Broken)
		}
	}
}

// A book's key costs as much with a thousand private spaces' files as with
// none: it is made once, with the book.
func TestTheSpaceBooksKeyCostsAlikeForAnyNumber(t *testing.T) {
	dir := t.TempDir()
	for i := range 200 {
		p := filepath.Join(dir, fmt.Sprintf("~u%d", i), "journal")
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("title = Journal\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	b := LoadSpaceBook(dir, nil)
	if n := testing.AllocsPerRun(10, func() { _ = b.Key() }); n != 0 {
		t.Errorf("a key costs %v allocations", n)
	}
}

// spaceTitleBreaks: the line breaks a heading or a name may hold, each of
// which a title refuses (as content's lineBreaks).
var spaceTitleBreaks = []string{"\n", "\r", "\r\n", "\v", "\f", "\x1c", "\x1d", "\x1e", "\u0085", " ", " "}

// A space's title is the first line of its home page and a line of its
// file: one with any line break is no title.
func TestASpacesTitleWithALineBreakIsRefused(t *testing.T) {
	t.Parallel()
	for _, br := range spaceTitleBreaks {
		if !SpaceTitleBad("Team" + br + "@other.md") {
			t.Errorf("%q: a space's title", br)
		}
	}
	if SpaceTitleBad("Team @other.md") {
		t.Error("a title of one line is refused")
	}
}

// A file with a repo line, which an older version wrote beside ended =
// private, is read as without it.
func TestASpaceFileWithARepoLineIsRead(t *testing.T) {
	for _, text := range []string{"members = alice:owns\nended = private\n", "members = alice:owns\nended = yes\n", "members = alice:owns\n"} {
		with, without := ParseSpace("shed", text+"repo = abc\n"), ParseSpace("shed", text)
		if with.Broken != "" || !reflect.DeepEqual(with, without) {
			t.Errorf("%q: %+v, without the line %+v", text, with, without)
		}
	}
}

// The spaces' log names a space's file where a line is of it, and may
// where it can't be read to its end or a line can't be read, as a write
// cut off leaves one, the next change's line after it on the same line.
func TestSpacesLogMayName(t *testing.T) {
	t.Parallel()
	for log, want := range map[string]bool{
		"":                          false,
		`{"space":"dev"}` + "\n \n": false,
		`{"space":"dev"}` + "\n" + `{"at":"2026-01-02T03:04:05Z","by":"","spa`: true,
		`{"at":"2026-01-0{"space":"main"}` + "\n" + `{"space":"dev"}`:          true,
		`{"space":"dev"}` + "\n" + `{"space":"main"}`:                          true,
		strings.Repeat("x", 1<<20+1) + "\n":                                    true,
		`{"space":"dev","added":["main:writes"]}`:                              false,
	} {
		if got := SpacesLogMayName(strings.NewReader(log), "main"); got != want {
			t.Errorf("%.60q: %v, want %v", log, got, want)
		}
	}
}
