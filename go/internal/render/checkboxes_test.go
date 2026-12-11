package render

import (
	"slices"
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

// The Nth checkbox is the Nth task line, frontmatter and code aside.
// A checkbox line's key stays when it is ticked and unticked (stamps and
// all), and differs from another line's.
func TestTaskLineKeys(t *testing.T) {
	t.Parallel()
	text := "---\n- [ ] not one\n---\n- [ ] a\n```\n- [ ] code\n```\n> - [x] b <!--t:2026-01-01T10:00:00 d:2026-01-02T10:00:00-->\n- [ ] c\n"
	keys := TaskLineKeys(text, noProblem(t))
	if len(keys) != 3 || keys[0] == keys[1] || keys[1] == keys[2] || len(keys[0]) != 8 {
		t.Fatalf("%v", keys)
	}
	for i := range keys {
		ticked := TaskLineKeys(ToggleNthCheckbox(text, i, true, at, noProblem(t)), noProblem(t))
		if !slices.Equal(ticked, keys) {
			t.Errorf("toggling %d: %v, was %v", i, ticked, keys)
		}
	}
}

func TestToggleNthCheckbox(t *testing.T) {
	t.Parallel()
	text := "---\n- [ ] not one\n---\n- [ ] a\n```\n- [ ] code\n```\n> - [x] b <!--t:2026-01-01T10:00:00 d:2026-01-02T10:00:00-->\n- [ ]\n"
	got := ToggleNthCheckbox(text, 1, true, at, noProblem(t))
	if !strings.Contains(got, "> - [ ] b <!--t:2026-01-01T10:00:00-->\n") {
		t.Errorf("untick: %q", got)
	}
	got = ToggleNthCheckbox(text, 0, true, at, noProblem(t))
	if !strings.Contains(got, "- [x] a <!--d:") || ToggleNthCheckbox(text, 2, true, at, noProblem(t)) != text {
		t.Errorf("tick: %q", got)
	}
}
