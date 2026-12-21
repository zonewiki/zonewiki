package pages

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
)

// A note's heading is one line: one with any line break would end up in
// the page's heading and in the links re-pointed at the section, the
// pages' that link to the note, as lines of their own. Refused by Append
// to page's check and by the append itself, with nothing written.
func TestANotesHeadingWithALineBreakIsRefused(t *testing.T) {
	t.Parallel()
	cn := pullsWiki(t, true, map[string]string{layouttest.Space("ops", "t.md"): "# T\n"})
	ph := sharedtest.HoldPages(t, cn)
	dana := access.AsUser("dana")
	for i, br := range lineBreaks {
		note, err := cn.CreateQuicknote(ph, dana, "idea", nil, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := cn.CreatePageOp(ph, dana, layouttest.Space("ops", "hub"), "# Hub\n\nSee [["+note+"]].\n", ""); err != nil {
			t.Fatal(err)
		}
		hub, page := wikiFile(cn, layouttest.Space("ops", "hub.md")), wikiFile(cn, layouttest.Space("ops", "t.md"))
		heading := strings.Repeat("x", i+1) + br + "@other.md" // a heading the page has no section of yet
		if _, ok := refusal.RefusalOf(cn.CheckAppend(dana, note, layouttest.Space("ops", "t"), heading, "")); !ok {
			t.Errorf("%q: Append to page's check doesn't refuse the heading", br)
		}
		_, _, _, err = cn.AppendQuicknote(ph, dana, note, layouttest.Space("ops", "t"), heading, "", "")
		if _, ok := refusal.RefusalOf(err); !ok {
			t.Errorf("%q: the append isn't refused: %v", br, err)
		}
		if wikiFile(cn, layouttest.Space("ops", "hub.md")) != hub || wikiFile(cn, layouttest.Space("ops", "t.md")) != page || !x3PageThere(t, cn, note) {
			t.Errorf("%q: the append wrote: %q", br, wikiFile(cn, layouttest.Space("ops", "hub.md")))
		}
		if _, err := cn.DeletePageOp(ph, dana, layouttest.Space("ops", "hub"), ""); err != nil {
			t.Fatal(err)
		}
	}
}

// A note's title is the note's first line, "# title": one with a line
// break is refused, by either door (the form's title, the tool's name).
func TestANotesTitleWithALineBreakIsRefused(t *testing.T) {
	t.Parallel()
	cn := pullsWiki(t, false, map[string]string{})
	ph := sharedtest.HoldPages(t, cn)
	for _, br := range lineBreaks {
		slug, err := cn.CreateQuicknote(ph, access.AsUser("dana"), "Idea"+br+"@other.md", nil, "")
		if _, ok := refusal.RefusalOf(err); !ok {
			t.Errorf("%q: the note is made: %v %q", br, err, wikiFile(cn, slug+".md"))
		}
	}
}

// The line an import adds to its home page names what was imported (an
// archive's or a vault's name): its words keep no line break.
func TestAnImportsLineHoldsNoLineBreak(t *testing.T) {
	t.Parallel()
	for _, br := range lineBreaks {
		if line := ImportLine("vault", "vault/index", "My"+br+"@other.md"); mdtext.HasLineBreak(line) {
			t.Errorf("%q: the import's line %q", br, line)
		}
	}
}
