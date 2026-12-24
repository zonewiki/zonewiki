package mdtext

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

var markRE = regexp.MustCompile(`\[[ xX]\]`)

// boxes: the task items of a text with one mark a line, as the parser
// (render's taskItems) finds them.
func boxes(text string) []TaskLine {
	var items []TaskLine
	for i, line := range SplitLines(text) {
		if at := markRE.FindStringIndex(line); at != nil {
			items = append(items, TaskLine{Index: i, Start: at[0] + 1, End: at[1] - 1})
		}
	}
	return items
}

// An item's key is its line's, wherever that is; of two with the same line
// each has its own, which a tick keeps and any other change of the text ends.
func TestTaskLineKeys(t *testing.T) {
	t.Parallel()
	keysOf := func(text string) []string { return TaskLineKeys(text, boxes(text)) }
	const alone, twins = "- [ ] a\n- [ ] b\n", "- [ ] a  \n- [x] a <!--d:2026-01-01T10:00:00 by:anna-->\n- [ ] b"

	was := keysOf(alone)
	if got := keysOf("new\n- [ ] new\n- [x] a <!--d:2026-01-01T10:00:00-->\n- [ ] b\n"); !slices.Equal(got[1:], was) {
		t.Errorf("moved and ticked: %v, was %v", got[1:], was)
	}

	was = keysOf(twins)
	if was[0] == was[1] {
		t.Errorf("twins with one key: %v", was)
	}
	at := time.Date(2026, 6, 13, 9, 0, 0, 0, time.UTC)
	now := twins
	for i := range was {
		for range 2 { // ticked and unticked, or the other way round
			now = ToggleCheckbox(now, boxes(now)[i], at, "bob")
			if got := keysOf(strings.TrimSpace(now)); !slices.Equal(got, was) {
				t.Errorf("%q: %v, was %v", now, got, was)
			}
		}
	}
	if got := keysOf(twins + "\nmore"); got[0] == was[0] || got[1] == was[1] || got[2] != was[2] {
		t.Errorf("text added: %v, was %v", got, was)
	}
}
