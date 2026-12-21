package people

import (
	"fmt"
	"os"
	"path/filepath"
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

// repo is read only beside ended = private; EndedPrivateOf names the
// one sole owner of such a file, readable whole, and no one else.
func TestSpaceRepoAndEndedPrivateOf(t *testing.T) {
	for _, tc := range []struct {
		text, repo string
		of         map[string]bool
	}{
		{"members = alice:owns\nended = private\nrepo = abc\n", "abc", map[string]bool{"alice": true, "bob": false}},
		{"members = alice:owns\nended = yes\nrepo = abc\n", "", map[string]bool{"alice": false}},
		{"members = alice:owns\nrepo = abc\n", "", map[string]bool{"alice": false}},
		{"members = alice:owns, bob:owns\nended = private\n", "", map[string]bool{"alice": false, "bob": false}},
		{"members = alice\nended = private\n", "", map[string]bool{"alice": false}},
		{"members = @dev:owns\nended = private\n", "", map[string]bool{"alice": false}},
		{"members = alice:owns, bad name\nended = private\n", "", map[string]bool{"alice": false}},
		{"members = alice:owns\nended = private\nwhat = else\n", "", map[string]bool{"alice": false}},
	} {
		sp := ParseSpace("shed", tc.text)
		if sp.Repo != tc.repo {
			t.Errorf("%q: repo %q, want %q", tc.text, sp.Repo, tc.repo)
		}
		for user, want := range tc.of {
			if got := sp.EndedPrivateOf(user); got != want {
				t.Errorf("%q: EndedPrivateOf(%s) %v, want %v", tc.text, user, got, want)
			}
		}
	}
}
