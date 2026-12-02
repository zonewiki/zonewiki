package render

import (
	"strings"
	"testing"
)

// A task's notes have no frontmatter: a leading --- block is text, and
// its box counts. Lines ending otherwise than in \n count as SplitLines
// counts them.
func TestNotesCheckboxes(t *testing.T) {
	notes := "---\n- [ ] one\n---\n<!-- - [ ] not -->\n- [ ] two\r\n- [ ] three"
	if n := len(taskItems(notes, false, noProblem(t))); n != 3 {
		t.Fatalf("%d boxes, want 3", n)
	}
	got := ToggleNthCheckbox(notes, 2, false, at, noProblem(t))
	if !strings.Contains(got, "- [x] three <!--d:") || !strings.Contains(got, "- [ ] two\r\n") {
		t.Errorf("%q", got)
	}
	if got := ToggleNthCheckbox(notes, 1, false, at, noProblem(t)); !strings.HasPrefix(got[strings.Index(got, "- [x] two"):], "- [x] two <!--d:") {
		t.Errorf("%q", got)
	}
}
