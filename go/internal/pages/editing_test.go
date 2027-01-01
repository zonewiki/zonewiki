package pages

import (
	"fmt"
	"reflect"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// editingReq: a request of user's, as the editor's poll makes it.
func editingReq(user string) *shared.Req { return &shared.Req{User: access.AsUser(user)} }

// Who edits a page is noted for a writer of it alone and told to who sees
// it and its past, never the asker itself; a section's heading line gives
// its text.
func TestEditingNowIsToldWhoSeesThePage(t *testing.T) {
	cn := importOpContent(t)
	cn.Settings().Users["bob"].Role = people.RoleAdmin // who writes the wiki's guide
	at := time.Unix(1_000_000, 0)
	alice, bob, vera := editingReq("alice"), editingReq("bob"), editingReq("vera")
	cn.SeenEditing(bob, "main/a", editingPage, "## Setup ##", true, "", "", at)
	cn.SeenEditing(bob, "main/wiki-guide", editingPage, "", false, "", "", at)
	cn.SeenEditing(alice, "main/a", editingPage, "", false, "", "", at)
	cn.SeenEditing(vera, "main/a", editingPage, "", false, "", "", at) // a viewer: may not write
	cn.SeenEditing(editingReq(store.Visitor), "main/a", editingPage, "", false, "", "", at)
	cn.SeenEditing(&shared.Req{}, "main/a", editingPage, "", false, "", "", at)
	cn.SeenEditing(nil, "main/a", editingPage, "", false, "", "", at)
	cn.SeenEditing(alice, layouttest.Own("alice", "mine"), editingPage, "## C#", true, "", "", at)
	cn.SeenEditing(bob, layouttest.Own("alice", "mine"), editingPage, "", false, "", "", at) // not his to write
	outside := &shared.Req{User: access.Asker{Name: "vera", OnlySpaces: true, Spaces: []string{"dev"}}}
	for _, c := range []struct {
		name string
		rq   *shared.Req
		slug string
		want []EditingUser
	}{
		{"to alice", alice, "main/a", []EditingUser{{Name: "bob", Section: "Setup"}}},
		{"to bob", bob, "main/a", []EditingUser{{Name: "alice"}}},
		{"to a viewer", vera, "main/a", []EditingUser{{Name: "alice"}, {Name: "bob", Section: "Setup"}}},
		{"to a visitor", editingReq(store.Visitor), "main/a", nil},
		{"in sharing mode", &shared.Req{User: access.AsUser("vera"), Sharing: true}, "main/a", []EditingUser{{Name: "alice"}, {Name: "bob", Section: "Setup"}}},
		{"the wiki's guide", vera, "main/wiki-guide", []EditingUser{{Name: "bob"}}},
		{"the wiki's guide, outside the main space", outside, "main/wiki-guide", nil},
		{"to no user", &shared.Req{}, "main/a", nil},
		{"to no request", nil, "main/a", nil},
		{"a page bob doesn't see", bob, layouttest.Own("alice", "mine"), nil},
		{"one's own page, alone on it", alice, layouttest.Own("alice", "mine"), nil},
	} {
		if got := cn.editingNow(c.rq, c.slug, at); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
		if got := cn.EditingAt(c.rq, c.slug, editingPage, "", false, at); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s, to an editor: %v, want %v", c.name, got, c.want)
		}
	}
	if !cn.IsEditingNow(alice, "main/a", "bob", at) || cn.IsEditingNow(bob, "main/a", "bob", at) || cn.IsEditingNow(editingReq(store.Visitor), "main/a", "bob", at) {
		t.Error("IsEditingNow doesn't follow editingNow")
	}
	cn.SeenEditing(&shared.Req{User: access.AsUser("alice"), Sharing: true}, "main/a", editingPage, "## C#", true, "", "", at) // noted while sharing too
	if got := cn.editingNow(bob, "main/a", at); !reflect.DeepEqual(got, []EditingUser{{Name: "alice", Section: "C#"}}) {
		t.Errorf("alice's section: %v", got)
	}
}

// An editor not seen for 30 s, or gone by a save on leaving, is no
// longer editing; a clock set back drops the note too; past the cap, a
// new page's note sweeps every old one.
func TestEditingNowForgetsEditorsGone(t *testing.T) {
	cn := importOpContent(t)
	at := time.Unix(1_000_000, 0)
	alice, bob := editingReq("alice"), editingReq("bob")
	cn.SeenEditing(bob, "main/a", editingPage, "", false, "", "", at)
	if got := cn.editingNow(alice, "main/a", at.Add(editingFor)); len(got) != 1 {
		t.Errorf("seen 30 s ago: %v", got)
	}
	if got := cn.editingNow(alice, "main/a", at.Add(editingFor+time.Second)); got != nil {
		t.Errorf("seen 31 s ago: %v", got)
	}
	if len(cn.editing.by) != 0 {
		t.Errorf("an old note kept: %v", cn.editing.by)
	}
	cn.SeenEditing(bob, "main/a", editingPage, "", false, "", "", at)
	if got := cn.editingNow(alice, "main/a", at.Add(-time.Second)); got != nil {
		t.Errorf("the clock set back: %v", got)
	}
	cn.SeenEditing(bob, "main/a", editingPage, "", false, "", "", at)
	cn.LeftEditing(alice, "main/a") // not hers to drop
	cn.LeftEditing(nil, "main/a")
	if got := cn.editingNow(alice, "main/a", at); len(got) != 1 {
		t.Errorf("dropped by another: %v", got)
	}
	cn.LeftEditing(bob, "main/a")
	if got := cn.editingNow(alice, "main/a", at); got != nil {
		t.Errorf("after bob left: %v", got)
	}
	for i := range editingCap {
		cn.SeenEditing(bob, fmt.Sprint("main/p", i), editingPage, "", false, "", "", at)
	}
	later := at.Add(time.Minute)
	cn.SeenEditing(bob, "main/fresh", editingPage, "", false, "", "", later)
	if len(cn.editing.by) != 1 {
		t.Errorf("past the cap, %d pages kept, want the new one alone", len(cn.editing.by))
	}
}

// A section's heading line gives its heading's text in the page: marks
// gone, a # in the text kept, a setext heading's too; a line the page has
// no section of gives none; a long one is cut.
func TestEditingSectionIsItsHeadingsText(t *testing.T) {
	for h, want := range map[string]string{
		"## Setup ##":      "Setup",
		"## C#":            "C#",
		"Setext":           "Setext",
		"### **Bold** one": "Bold one",
		"## Made up":       "",
		"## Twice":         "",
		"":                 "",
	} {
		if got := sectionHeading(editingPage, h); got != want {
			t.Errorf("%q: %q, want %q", h, got, want)
		}
	}
	cn := importOpContent(t)
	long := "## " + fmt.Sprintf("%0200d", 0)
	cn.SeenEditing(editingReq("bob"), "main/a", "# A\n\n"+long+"\n", long, true, "", "", time.Unix(1, 0))
	if got := cn.editingNow(editingReq("alice"), "main/a", time.Unix(1, 0)); len(got) != 1 || len([]rune(got[0].Section)) != editingSectionMax {
		t.Errorf("a long heading: %v", got)
	}
}

// editingPage: the page the editing tests' editors poll, as it stands.
const editingPage = "# A\n\n## Setup ##\n\n## C#\n\nSetext\n------\n\n### **Bold** one\n\n## Twice\n\n## Twice\n"

// editingLinesTold: the lines EditingAt tells rq of the others on slug,
// in the frame of the section h heads in page (the whole page for ""), by
// name; -1 for one told without a line.
func editingLinesTold(cn *Pages, rq *shared.Req, slug, page, h string, now time.Time) map[string]int {
	told := map[string]int{}
	for _, e := range cn.EditingAt(rq, slug, page, h, h != "", now) {
		told[e.Name] = -1
		if e.Line != nil {
			told[e.Name] = *e.Line
		}
	}
	return told
}

// The line bob's caret is in, in his frame (the page, or his section's
// lines, trailing blank lines trimmed), is a line of the page, and is
// told to alice in hers: the page's line, her section's, none outside her
// section or where hers isn't there once. A line sent as anything but 1
// to 6 digits, past the frame, at a hash not the page's, or in a section
// not there once is none, the note kept.
func TestAnEditorsPlaceIsALineOfThePage(t *testing.T) {
	cn := importOpContent(t)
	at, held := time.Unix(1_000_000, 0), mdtext.ContentHash(editingPage)
	alice, bob := editingReq("alice"), editingReq("bob")
	for _, c := range []struct {
		h, held, at string
		want        map[string]int // alice's frame ("", "Setext", "## Setup ##", "## Made up", "## Twice"): bob's line
	}{
		{"Setext", held, "1", map[string]int{"": 7, "Setext": 1, "## Setup ##": -1, "## Made up": -1, "## Twice": -1}},
		{"Setext", held, "2", map[string]int{"": -1, "Setext": -1}}, // the blank line after it, trimmed
		{"", held, "8", map[string]int{"": 8, "Setext": -1}},
		{"", held, "0", map[string]int{"": 0, "Setext": -1, "## Setup ##": -1}},
		{"", held, "2", map[string]int{"": 2, "## Setup ##": 0}},
		{"", held, "14", map[string]int{"": 14}}, // the line after the last newline
		{"", held, "000006", map[string]int{"": 6, "Setext": 0}},
		{"", held, "15", map[string]int{"": -1}},
		{"## Made up", held, "0", map[string]int{"": -1}},
		{"## Twice", held, "0", map[string]int{"": -1}},
		{"", "", "1", map[string]int{"": -1}},
		{"", mdtext.ContentHash("# A\n"), "1", map[string]int{"": -1}},
		{"", held, "", map[string]int{"": -1}},
		{"", held, "1234567", map[string]int{"": -1}},
		{"", held, "+1", map[string]int{"": -1}},
		{"", held, "-0", map[string]int{"": -1}},
		{"", held, " 1", map[string]int{"": -1}},
		{"", held, "1.0", map[string]int{"": -1}},
		{"", held, "0x1", map[string]int{"": -1}},
		{"", held, "٣", map[string]int{"": -1}},
	} {
		cn.SeenEditing(bob, "main/a", editingPage, c.h, c.h != "", c.held, c.at, at)
		for h, want := range c.want {
			if got := editingLinesTold(cn, alice, "main/a", editingPage, h, at); !reflect.DeepEqual(got, map[string]int{"bob": want}) {
				t.Errorf("bob at %q of %q (%.8s), to alice on %q: %v, want %d", c.at, c.h, c.held, h, got, want)
			}
		}
	}
	// Characters of several bytes before and in a section: its lines are
	// counted by characters, as a save finds it; a CRLF page's section
	// ends as its editor holds it, the blank lines after it trimmed.
	for _, c := range []struct {
		page, at string
		want     map[string]int
	}{
		{"# Ä\n\nüöäßé€😀\n\n## S\n\nx 😀\n\n## T\n", "2", map[string]int{"": 6, "## S": 2, "## T": -1}},
		{"# Ä\n\nüöäßé€😀\n\n## S\n\nx 😀\n\n## T\n", "3", map[string]int{"": -1, "## S": -1}},
		{"# A\r\n\r\n## S\r\n\r\nx\r\n\r\n## T\r\n", "2", map[string]int{"": 4, "## S": 2}},
		{"# A\r\n\r\n## S\r\n\r\nx\r\n\r\n## T\r\n", "3", map[string]int{"": -1, "## S": -1}},
	} {
		cn.SeenEditing(bob, "main/m", c.page, "## S", true, mdtext.ContentHash(c.page), c.at, at)
		for h, want := range c.want {
			if got := editingLinesTold(cn, alice, "main/m", c.page, h, at); !reflect.DeepEqual(got, map[string]int{"bob": want}) {
				t.Errorf("bob at %q of ## S in %q, to alice on %q: %v, want %d", c.at, c.page, h, got, want)
			}
		}
	}
	// A section's editor whose heading line was blanked sends h empty: a
	// section found nowhere, never the whole page, as it holds a section.
	cn.SeenEditing(bob, "main/a", editingPage, "", true, held, "2", at)
	if got := editingLinesTold(cn, alice, "main/a", editingPage, "", at); !reflect.DeepEqual(got, map[string]int{"bob": -1}) {
		t.Errorf("bob in a section with an empty h, to alice on the page: %v", got)
	}
	cn.SeenEditing(bob, "main/a", editingPage, "", false, held, "2", at)
	if got := cn.EditingAt(alice, "main/a", editingPage, "", true, at); len(got) != 1 || got[0].Line != nil {
		t.Errorf("bob on the page's line 2, to alice in a section with an empty h: %v", got)
	}
}

// A line is told only to an editor of the page (who may write it), never
// by editingNow (the page view's), to a viewer, a visitor
// or without a request; it is told only at the hash it was noted at
// (after a save, none until bob's next poll); a poll without a line, a
// leave and 30 s without a poll drop it.
func TestAnEditorsPlaceIsToldToEditorsAtItsHash(t *testing.T) {
	cn := importOpContent(t)
	at, held := time.Unix(1_000_000, 0), mdtext.ContentHash(editingPage)
	alice, bob, vera := editingReq("alice"), editingReq("bob"), editingReq("vera")
	cn.SeenEditing(bob, "main/a", editingPage, "", false, held, "2", at)
	if got := editingLinesTold(cn, alice, "main/a", editingPage, "", at); got["bob"] != 2 {
		t.Fatalf("to alice: %v", got)
	}
	if got := cn.editingNow(alice, "main/a", at); len(got) != 1 || got[0].Line != nil {
		t.Errorf("editingNow: %v", got)
	}
	if got := editingLinesTold(cn, vera, "main/a", editingPage, "", at); !reflect.DeepEqual(got, map[string]int{"bob": -1}) {
		t.Errorf("to a viewer: %v", got)
	}
	for name, rq := range map[string]*shared.Req{"a visitor": editingReq(store.Visitor), "no user": {}, "no request": nil} {
		if got := cn.EditingAt(rq, "main/a", editingPage, "", false, at); got != nil {
			t.Errorf("to %s: %v", name, got)
		}
	}
	saved := editingPage + "\nalice's\n"
	if got := editingLinesTold(cn, alice, "main/a", saved, "", at); !reflect.DeepEqual(got, map[string]int{"bob": -1}) {
		t.Errorf("after a save: %v", got)
	}
	cn.SeenEditing(bob, "main/a", editingPage, "", false, held, "", at)
	if got := editingLinesTold(cn, alice, "main/a", editingPage, "", at); !reflect.DeepEqual(got, map[string]int{"bob": -1}) {
		t.Errorf("after a poll without a line: %v", got)
	}
	cn.SeenEditing(bob, "main/a", editingPage, "", false, held, "2", at)
	cn.LeftEditing(bob, "main/a")
	cn.SeenEditing(bob, "main/a", editingPage, "", false, "", "", at)
	if got := editingLinesTold(cn, alice, "main/a", editingPage, "", at); !reflect.DeepEqual(got, map[string]int{"bob": -1}) {
		t.Errorf("after bob left and came back: %v", got)
	}
	cn.SeenEditing(bob, "main/a", editingPage, "", false, held, "2", at)
	later := at.Add(editingFor + time.Second)
	if got := editingLinesTold(cn, alice, "main/a", editingPage, "", later); len(got) != 0 {
		t.Errorf("31 s on: %v", got)
	}
	cn.SeenEditing(bob, "main/a", editingPage, "", false, "", "", later)
	if got := editingLinesTold(cn, alice, "main/a", editingPage, "", later); !reflect.DeepEqual(got, map[string]int{"bob": -1}) {
		t.Errorf("31 s on, back: %v", got)
	}
}
