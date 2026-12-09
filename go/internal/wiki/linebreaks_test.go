package wiki

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/content"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
)

// lineBreaks: the line breaks a heading or a name may hold, each of which
// a reader of the page's lines (mdtext.SplitLines) ends a line at.
var lineBreaks = []string{"\n", "\r", "\r\n", "\v", "\f", "\x1c", "\x1d", "\x1e", "\u0085", " ", " "}

// A note's heading is one line: one with any line break would end up in
// the page's heading and in the links re-pointed at the section, the
// pages' that link to the note, as lines of their own. Refused by Append
// to page's check and by the append itself, with nothing written.
func TestANotesHeadingWithALineBreakIsRefused(t *testing.T) {
	t.Parallel()
	wk := pullsWiki(t, true, map[string]string{"spaces/ops/t.md": "# T\n"})
	dana := access.AsUser("dana")
	for i, br := range lineBreaks {
		note, err := wk.CreateQuicknote(dana, "idea", nil, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := wk.CreatePageOp(dana, "spaces/ops/hub", "# Hub\n\nSee [["+note+"]].\n", ""); err != nil {
			t.Fatal(err)
		}
		hub, page := wikiFile(wk, "spaces/ops/hub.md"), wikiFile(wk, "spaces/ops/t.md")
		heading := strings.Repeat("x", i+1) + br + "@other.md" // a heading the page has no section of yet
		if _, ok := refusal.RefusalOf(wk.CheckAppend(dana, note, "spaces/ops/t", heading)); !ok {
			t.Errorf("%q: Append to page's check doesn't refuse the heading", br)
		}
		_, _, _, err = wk.AppendQuicknote(dana, note, "spaces/ops/t", heading, "")
		if _, ok := refusal.RefusalOf(err); !ok {
			t.Errorf("%q: the append isn't refused: %v", br, err)
		}
		if wikiFile(wk, "spaces/ops/hub.md") != hub || wikiFile(wk, "spaces/ops/t.md") != page || !pagefiles.Exists(wk.SafePath(note)) {
			t.Errorf("%q: the append wrote: %q", br, wikiFile(wk, "spaces/ops/hub.md"))
		}
		if _, err := wk.DeletePageOp(dana, "spaces/ops/hub", ""); err != nil {
			t.Fatal(err)
		}
	}
}

// A note's title is the note's first line, "# title": one with a line
// break is refused, by either door (the form's title, the tool's name).
func TestANotesTitleWithALineBreakIsRefused(t *testing.T) {
	t.Parallel()
	wk := pullsWiki(t, false, map[string]string{})
	for _, br := range lineBreaks {
		slug, err := wk.CreateQuicknote(access.AsUser("dana"), "Idea"+br+"@other.md", nil, "")
		if _, ok := refusal.RefusalOf(err); !ok {
			t.Errorf("%q: the note is made: %v %q", br, err, wikiFile(wk, slug+".md"))
		}
	}
}

// A tag's new name is written into every page whose embeds name the tag:
// one with a line break is refused, with nothing written (the tag's
// clean-up makes a hyphen of most, but leaves U+001C-U+001E, which end a
// line).
func TestATagsNewNameWithALineBreakIsRefused(t *testing.T) {
	t.Parallel()
	wk := pullsWiki(t, false, map[string]string{"spaces/ops/p.md": "# P\n\n[[tasks: tag=old]]\n"})
	for _, br := range lineBreaks {
		_, err := wk.RenameTagOp(access.AsUser("dana"), "old", "new"+br+"@other.md", false, "")
		if _, ok := refusal.RefusalOf(err); !ok {
			t.Errorf("%q: the rename isn't refused: %v", br, err)
		}
		if got := wikiFile(wk, "spaces/ops/p.md"); got != "# P\n\n[[tasks: tag=old]]\n" {
			t.Fatalf("%q: the rename wrote %q", br, got)
		}
	}
}

// A space's title is the first line of its home page and a line of its
// file: one with any line break is no title.
func TestASpacesTitleWithALineBreakIsRefused(t *testing.T) {
	t.Parallel()
	for _, br := range lineBreaks {
		if !people.SpaceTitleBad("Team" + br + "@other.md") {
			t.Errorf("%q: a space's title", br)
		}
	}
}

// The line an import adds to its home page names what was imported (an
// archive's or a vault's name): its words keep no line break.
func TestAnImportsLineHoldsNoLineBreak(t *testing.T) {
	t.Parallel()
	for _, br := range lineBreaks {
		if line := content.ImportLine("vault", "vault/index", "My"+br+"@other.md"); mdtext.HasLineBreak(line) {
			t.Errorf("%q: the import's line %q", br, line)
		}
	}
}
