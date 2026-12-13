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
	there := map[string]bool{"home": true, "spaces/dev/x": true}
	stays := func(slug string) bool { return there[slug] }
	for _, c := range []struct{ in, want string }{
		{"See [[idea]].", "See [[spaces/dev/idea|idea]]."},
		{"[[Big Idea|An idea]]", "[[spaces/dev/big-idea|An idea]]"},
		{"[[idea#Top]]", "[[spaces/dev/idea#Top|idea › Top]]"},
		{"[[idea#Top|There]]", "[[spaces/dev/idea#Top|There]]"},
		{"[[ projects/Plan ]]", "[[spaces/dev/projects/plan|projects/Plan]]"},
		{"| [[idea\\|Idea]] |", "| [[spaces/dev/idea\\|Idea]] |"},
		{"[[home]] [[Home]]", "[[home]] [[Home]]"},
		{"[[/idea]] [[ /idea|x]]", "[[/idea]] [[ /idea|x]]"},
		{"[[spaces/dev/x]]", "[[spaces/dev/x]]"},
		{"[[task:abcd1234]] [[tasks: list=inbox]] [[Tasks: tag=x]]", "[[task:abcd1234]] [[tasks: list=inbox]] [[Tasks: tag=x]]"},
		{"[[#Top]] [[]] [[ ]]", "[[#Top]] [[]] [[ ]]"},
		{"`[[idea]]`\n\n```\n[[idea]]\n```\n", "`[[idea]]`\n\n```\n[[idea]]\n```\n"},
		{"[[two\nlines]]", "[[two\nlines]]"},
	} {
		if got, _ := PointLinksInto(c.in, "spaces/dev", stays); got != c.want {
			t.Errorf("PointLinksInto(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// What it pointed at is each slug once, in order; a text it changes
// nothing in comes back as it was, with none.
func TestPointLinksIntoSaysWhatItPointedAt(t *testing.T) {
	stays := func(slug string) bool { return strings.HasPrefix(slug, "spaces/") }
	got, pointed := PointLinksInto("[[b]] [[a]] [[B|again]] [[spaces/~/alice/j/c]]", "spaces/~/alice/j", stays)
	if got != "[[spaces/~/alice/j/b|b]] [[spaces/~/alice/j/a|a]] [[spaces/~/alice/j/b|again]] [[spaces/~/alice/j/c]]" {
		t.Errorf("text: %q", got)
	}
	if want := []string{"spaces/~/alice/j/b", "spaces/~/alice/j/a"}; !slices.Equal(pointed, want) {
		t.Errorf("pointed %q, want %q", pointed, want)
	}
	if text, pointed := PointLinksInto("no links", "spaces/dev", stays); text != "no links" || pointed != nil {
		t.Errorf("%q %q", text, pointed)
	}
}
