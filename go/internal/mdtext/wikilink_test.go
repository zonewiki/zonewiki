package mdtext

import (
	"slices"
	"strings"
	"testing"
)

// A bare link to a page that isn't there is pointed into the folder and
// reads as before; a link to a page there, a path from the top ("/"), a
// task's or a list's, one in code and one across lines stay as written.
func TestPointLinksIntoPointsBareMissingLinks(t *testing.T) {
	there := map[string]bool{"home": true, "dev/x": true, "Meeting Notes": true}
	lp := LinkPointing{Folder: "dev", Rendered: func(_ int, inner string) bool { return inner != "unrendered" },
		Stays: func(page, slug string) bool { return there[LinkSlug(page, func(n string) bool { return there[n] })] }}
	for _, c := range []struct{ in, want string }{
		{"See [[idea]].", "See [[dev/idea|idea]]."},
		{"[[Big Idea|An idea]]", "[[dev/big-idea|An idea]]"},
		{"[[idea#Top]]", "[[dev/idea#Top|idea › Top]]"},
		{"[[idea#Top|There]]", "[[dev/idea#Top|There]]"},
		{"[[ projects/Plan ]]", "[[dev/projects/plan|projects/Plan]]"},
		{"| [[idea\\|Idea]] |", "| [[dev/idea\\|Idea]] |"},
		{"[[home]] [[Home]]", "[[home]] [[Home]]"},
		{"[[/idea]] [[ /idea|x]]", "[[/idea]] [[ /idea|x]]"},
		{"[[dev/x]]", "[[dev/x]]"},
		{"[[task:abcd1234]] [[tasks: list=inbox]] [[Tasks: tag=x]]", "[[task:abcd1234]] [[tasks: list=inbox]] [[Tasks: tag=x]]"},
		{"[[#Top]] [[]] [[ ]]", "[[#Top]] [[]] [[ ]]"},
		{"`[[idea]]`\n\n```\n[[idea]]\n```\n", "`[[idea]]`\n\n```\n[[idea]]\n```\n"},
		{"[[two\nlines]]", "[[two\nlines]]"},
		{"[[Meeting Notes]]", "[[Meeting Notes]]"},
		{"\\[[idea]] [[unrendered]]", "\\[[idea]] [[unrendered]]"},
		{"---\nup: [[idea]]\n---\n[[idea]]\n", "---\nup: [[idea]]\n---\n[[dev/idea|idea]]\n"},
	} {
		if got, _ := PointLinksInto(c.in, lp); got != c.want {
			t.Errorf("PointLinksInto(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// What it pointed at is each slug once, in order; a text it changes
// nothing in comes back as it was, with none.
func TestPointLinksIntoSaysWhatItPointedAt(t *testing.T) {
	lp := LinkPointing{Folder: "~/alice/home/j", Rendered: func(int, string) bool { return true },
		Stays: func(_, slug string) bool { return strings.HasPrefix(slug, "spaces/") }}
	got, pointed := PointLinksInto("[[b]] [[a]] [[B|again]] [[~/alice/home/j/c]]", lp)
	if got != "[[~/alice/home/j/b|b]] [[~/alice/home/j/a|a]] [[~/alice/home/j/b|again]] [[~/alice/home/j/c]]" {
		t.Errorf("text: %q", got)
	}
	if want := []string{"~/alice/home/j/b", "~/alice/home/j/a"}; !slices.Equal(pointed, want) {
		t.Errorf("pointed %q, want %q", pointed, want)
	}
	if text, pointed := PointLinksInto("no links", lp); text != "no links" || pointed != nil {
		t.Errorf("%q %q", text, pointed)
	}
}
