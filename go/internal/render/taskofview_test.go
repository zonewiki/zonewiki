package render

import (
	"slices"
	"strings"
	"testing"
)

// The box a view shows is found in the text as it is now by its key, or
// not at all: never another one, be it one with the same line.
func TestTaskOfView(t *testing.T) {
	t.Parallel()
	twins := "# Mon\n\n- [ ] milk\n\n# Tue\n\n- [ ] milk\n- [ ] tea\n"
	for _, c := range []struct {
		what, view, now string
		want            []int // where each box of the view is now
	}{
		{"unchanged", twins, twins, []int{0, 1, 2}},
		{"an item above", "- [ ] a\n- [ ] b\n", "- [ ] new\n- [ ] a\n- [ ] b\n", []int{1, 2}},
		{"an item gone", "- [ ] a\n- [ ] b\n", "- [ ] b\n", []int{-1, 0}},
		{"an item above twins", "- [ ] a\n- [ ] a\n- [ ] b\n", "- [ ] new\n- [ ] a\n- [ ] a\n- [ ] b\n", []int{-1, -1, 3}},
		{"Mon's twin removed, Wed's added", twins, "# Mon\n\n# Tue\n\n- [ ] milk\n- [ ] tea\n\n# Wed\n\n- [ ] milk\n", []int{-1, -1, 1}},
		{"Mon's twin removed", twins, "# Mon\n\n# Tue\n\n- [ ] milk\n- [ ] tea\n", []int{-1, -1, 1}},
		{"twins under other headings", twins, strings.NewReplacer("Mon", "Tue", "Tue", "Mon").Replace(twins), []int{-1, -1, 2}},
		{"one line now there twice", "- [ ] a\n- [ ] b\n", "- [ ] a\n- [ ] b\n- [ ] a\n", []int{-1, 1}},
		{"no box left", "- [ ] a\n", "a\n", []int{-1}},
		{"a line around twins changed", twins, strings.Replace(twins, "# Tue", "# Tuesday", 1), []int{-1, -1, 2}},
	} {
		for i, key := range TaskLineKeys(c.view, false, noProblem(t)) {
			if got := TaskOfView(c.now, i, &key, false, noProblem(t)); got != c.want[i] {
				t.Errorf("%s: box %d is at %d, want %d", c.what, i, got, c.want[i])
			}
		}
	}
}

// A key no box has takes no place; a view that sends none goes by the
// place, if there is one.
func TestTaskOfViewByAKeyThatIsNone(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"", "nonsense", strings.Repeat("a", 1<<16)} {
		if got := TaskOfView("- [ ] a\n- [ ] b\n", 1, &key, false, noProblem(t)); got != -1 {
			t.Errorf("key %.10q: %d", key, got)
		}
	}
	for idx, want := range []int{0, 1, -1} {
		if got := TaskOfView("- [ ] a\n- [ ] a\n", idx, nil, false, noProblem(t)); got != want {
			t.Errorf("no key, place %d: %d", idx, got)
		}
	}
}

// Ticks change no key, twins' neither, whoever ticks which item and however
// often, whatever stamps, blanks and line ends the lines had; and what else
// changes in the text does change the twins'.
func TestTicksKeepTwinsKeys(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"---\ntags: a\n---\n- [ ] a\n- [ ] a\n- [ ] b\n",
		"- [x] a <!--d:2026-01-01T10:00:00 by:anna-->\n- [ ] a\n- [ ] b",
		"- [ ] a <!--t:2026-01-01T10:00:00-->\n- [x] a <!--t:2026-01-01T11:00:00 d:2026-01-02T10:00:00 by:bob-->\n",
		"- [ ] a  \r\n- [ ] a\r\n  - [ ] b <!--d:2026-01-01T10:00:00--> more\r\n\r\ntext  \r\n",
		"> - [ ] a <!--t:2026-01-01T10:00:00-->  \n> - [ ] a\n\n1. [X] a <!--d:2026-01-01T10:00:00--> <!--d:2026-01-01T10:00:00-->\n   more\n",
	} {
		keys := TaskLineKeys(text, true, noProblem(t))
		if sorted := slices.Sorted(slices.Values(keys)); len(slices.Compact(sorted)) != len(keys) {
			t.Errorf("%q: two boxes with one key: %v", text, keys)
		}
		now := text
		for round, by := range []string{"anna", "bob", ""} {
			for i := range keys {
				now = ToggleNthCheckbox(now, i, nil, true, at, by, noProblem(t))
				// Saved as a task's description is, without blanks around it.
				for _, saved := range []string{now, strings.TrimSpace(now)} {
					if got := TaskLineKeys(saved, true, noProblem(t)); !slices.Equal(got, keys) {
						t.Fatalf("%q, round %d, box %d by %q: %v, was %v", saved, round, i, by, got, keys)
					}
				}
			}
		}
	}
	was := TaskLineKeys("- [ ] a <!--t:2026-01-01T10:00:00-->\n- [ ] a\n", false, noProblem(t))
	for _, now := range []string{
		"- [ ] a <!--t:2026-01-01T10:00:09-->\n- [ ] a\n", // a made stamp is no tick's
		"- [ ] a <!--t:2026-01-01T10:00:00-->\n- [ ] a\n\nmore\n",
		"- [ ] a <!--t:2026-01-01T10:00:00-->\n  - [ ] a\n",
	} {
		if got := TaskLineKeys(now, false, noProblem(t)); got[0] == was[0] || got[1] == was[1] {
			t.Errorf("%q keeps a twin's key", now)
		}
	}
}

// Every box shown is found at its own mark, also one whose item is a table
// or a heading, and one in a footnote, which stands above in the text and
// is shown last: a box left out gave each after it the next one's key.
func TestEachBoxShownHasItsOwnMark(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		text string
		want []string // the line of each box, as shown
	}{
		{"- [ ] | a |\n  |---|\n  | x |\n- [ ] b\n- [ ] c\n", []string{"- [ ] | a |", "- [ ] b", "- [ ] c"}},
		{"- [ ] a\n  ===\n- [ ] b\n- [ ] c\n", []string{"- [ ] a", "- [ ] b", "- [ ] c"}},
		{"x[^1]\n\n[^1]: note\n\n    - [ ] f\n\n- [ ] a\n- [ ] b\n", []string{"- [ ] a", "- [ ] b", "    - [ ] f"}},
	} {
		if n := strings.Count(render(t, c.text, Env{}), `class="task-list-item-checkbox"`); n != len(c.want) {
			t.Errorf("%q: %d boxes shown", c.text, n)
		}
		keys, on := TaskLineKeys(c.text, false, noProblem(t)), true
		if len(keys) != len(c.want) || len(TaskMarkOffsets(c.text, false, noProblem(t))) != len(c.want) {
			t.Fatalf("%q: keys %v", c.text, keys)
		}
		lines := strings.Split(c.text, "\n")
		for i, line := range c.want {
			found := TaskOfView(c.text, i, &keys[i], false, noProblem(t))
			now := strings.Split(ToggleNthCheckbox(c.text, found, &on, false, at, "", noProblem(t)), "\n")
			nth := slices.Index(lines, line)
			if !strings.HasPrefix(now[nth], strings.Replace(line, "[ ]", "[x]", 1)) || strings.Count(strings.Join(now, "\n"), "[x]") != 1 {
				t.Errorf("%q: box %d ticks %q", c.text, i, now)
			}
			if off := TaskMarkOffsets(c.text, false, noProblem(t))[i]; off != strings.Index(c.text, line)+strings.Index(line, "[ ]")+1 {
				t.Errorf("%q: box %d's mark is at %d", c.text, i, off)
			}
		}
	}
}
