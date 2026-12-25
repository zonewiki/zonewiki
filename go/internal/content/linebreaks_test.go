package content

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
)

// lineBreaks: the line breaks a heading or a name may hold, each of which
// a reader of the page's lines (mdtext.SplitLines) ends a line at.
var lineBreaks = []string{"\n", "\r", "\r\n", "\v", "\f", "\x1c", "\x1d", "\x1e", "\u0085", " ", " "}

// A tag's new name is written into every page whose embeds name the tag:
// one with a line break is refused, with nothing written (the tag's
// clean-up makes a hyphen of most, but leaves U+001C-U+001E, which end a
// line).
func TestATagsNewNameWithALineBreakIsRefused(t *testing.T) {
	t.Parallel()
	cn := pullsWiki(t, map[string]string{layouttest.Space("ops", "p.md"): "# P\n\n[[tasks: tag=old]]\n"})
	ph := sharedtest.HoldPages(t, cn)
	for _, br := range lineBreaks {
		_, err := cn.RenameTagOp(ph, access.AsUser("dana"), "old", "new"+br+"@other.md", false, "")
		if _, ok := refusal.RefusalOf(err); !ok {
			t.Errorf("%q: the rename isn't refused: %v", br, err)
		}
		if got, _ := accesstest.DataFile(t, cn.Access, layouttest.Space("ops", "p.md")); got != "# P\n\n[[tasks: tag=old]]\n" {
			t.Fatalf("%q: the rename wrote %q", br, got)
		}
	}
}
