package render

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// A task's notes have no frontmatter: a leading --- block is text, and
// its box counts. Lines ending otherwise than in \n count as SplitLines
// counts them.
func TestNotesCheckboxes(t *testing.T) {
	notes := "---\n- [ ] one\n---\n<!-- - [ ] not -->\n- [ ] two\r\n- [ ] three"
	if n := len(taskItems(notes, false, noProblem(t))); n != 3 {
		t.Fatalf("%d boxes, want 3", n)
	}
	got := ToggleNthCheckbox(notes, 2, nil, false, at, "", noProblem(t))
	if !strings.Contains(got, "- [x] three <!--d:") || !strings.Contains(got, "- [ ] two\r\n") {
		t.Errorf("%q", got)
	}
	if got := ToggleNthCheckbox(notes, 1, nil, false, at, "", noProblem(t)); !strings.HasPrefix(got[strings.Index(got, "- [x] two"):], "- [x] two <!--d:") {
		t.Errorf("%q", got)
	}
}

// The Nth checkbox is the Nth task line, frontmatter and code aside.
// A checkbox line's key stays when it is ticked and unticked (stamps and
// all), and differs from another line's.
func TestTaskLineKeys(t *testing.T) {
	t.Parallel()
	text := "---\n- [ ] not one\n---\n- [ ] a\n```\n- [ ] code\n```\n> - [x] b <!--t:2026-01-01T10:00:00 d:2026-01-02T10:00:00-->\n- [ ] c\n"
	keys := TaskLineKeys(text, true, noProblem(t))
	if len(keys) != 3 || keys[0] == keys[1] || keys[1] == keys[2] || len(keys[0]) != 8 {
		t.Fatalf("%v", keys)
	}
	for i := range keys {
		ticked := TaskLineKeys(ToggleNthCheckbox(text, i, nil, true, at, "anna", noProblem(t)), true, noProblem(t))
		if !slices.Equal(ticked, keys) {
			t.Errorf("toggling %d: %v, was %v", i, ticked, keys)
		}
	}
}

func TestToggleNthCheckbox(t *testing.T) {
	t.Parallel()
	text := "---\n- [ ] not one\n---\n- [ ] a\n```\n- [ ] code\n```\n> - [x] b <!--t:2026-01-01T10:00:00 d:2026-01-02T10:00:00-->\n- [ ]\n"
	got := ToggleNthCheckbox(text, 1, nil, true, at, "", noProblem(t))
	if !strings.Contains(got, "> - [ ] b <!--t:2026-01-01T10:00:00-->\n") {
		t.Errorf("untick: %q", got)
	}
	got = ToggleNthCheckbox(text, 0, nil, true, at, "", noProblem(t))
	if !strings.Contains(got, "- [x] a <!--d:") || ToggleNthCheckbox(text, 2, nil, true, at, "", noProblem(t)) != text {
		t.Errorf("tick: %q", got)
	}
}

// A tick records who ticked (by:name, after the time), in either stamp;
// unticking takes the name out with the time, and a tick without a name
// (a wiki without users) writes none.
func TestTickRecordsWho(t *testing.T) {
	t.Parallel()
	stamp := at.Format("2006-01-02T15:04:05")
	text := "- [ ] a\n- [ ] b <!--t:2026-01-01T10:00:00-->\n"
	got := ToggleNthCheckbox(ToggleNthCheckbox(text, 0, nil, true, at, "anna-b", noProblem(t)), 1, nil, true, at, "anna-b", noProblem(t))
	want := "- [x] a <!--d:" + stamp + " by:anna-b-->\n- [x] b <!--t:2026-01-01T10:00:00 d:" + stamp + " by:anna-b-->\n"
	if got != want {
		t.Fatalf("ticked: %q, want %q", got, want)
	}
	if back := ToggleNthCheckbox(ToggleNthCheckbox(got, 0, nil, true, at, "bob", noProblem(t)), 1, nil, true, at, "bob", noProblem(t)); back != text {
		t.Errorf("unticked: %q, want %q", back, text)
	}
	retick := ToggleNthCheckbox("- [ ] a <!--d:2026-01-01T10:00:00 by:anna-->\n", 0, nil, true, at, "bob", noProblem(t))
	if retick != "- [x] a <!--d:"+stamp+" by:bob-->\n" {
		t.Errorf("a stamp left by hand, ticked again: %q", retick)
	}
	if plain := ToggleNthCheckbox(text, 0, nil, true, at, "", noProblem(t)); strings.Contains(plain, "by:") {
		t.Errorf("no name: %q", plain)
	}
}

// Two texts are ticks apart where only checkboxes' marks and the ticks'
// stamps differ; a word, a moved line, the frontmatter or a "[x]" in code
// (no checkbox) tells them apart, and so does anything on a task line
// a tick doesn't write (a stamp typed or taken away, trailing spaces);
// equal texts are not ticks apart.
func TestOnlyTicksApart(t *testing.T) {
	t.Parallel()
	was := "---\ntitle: T\n---\n# T\n\n- [ ] a\n- [x] b <!--t:2026-01-01T10:00:00 d:2026-01-02T10:00:00-->\n```\n- [ ] code\n```\n- [ ] c"
	ticked := ToggleNthCheckbox(ToggleNthCheckbox(was, 0, nil, true, at, "anna", noProblem(t)), 1, nil, true, at, "", noProblem(t))
	for _, c := range []struct {
		name, now string
		want      bool
	}{
		{"the same text", was, false},
		{"ticks only, a stamp added and one taken", ticked, true},
		{"the last line ticked, no line end", ToggleNthCheckbox(was, 2, nil, true, at, "", noProblem(t)), true},
		{"ticks plus a word", strings.Replace(ticked, "- [x] a", "- [x] a word", 1), false},
		{"a word elsewhere", strings.Replace(ticked, "# T", "# T2", 1), false},
		{"a task line moved", strings.Replace(was, "- [ ] a\n- [x] b <!--t:2026-01-01T10:00:00 d:2026-01-02T10:00:00-->\n",
			"- [x] b <!--t:2026-01-01T10:00:00 d:2026-01-02T10:00:00-->\n- [ ] a\n", 1), false},
		{"a task line indented", strings.Replace(ticked, "- [x] a", "  - [x] a", 1), false},
		{"a line end added", was + "\n", false},
		{"the frontmatter changed", strings.Replace(ticked, "title: T", "title: U", 1), false},
		{"a box in a code block", strings.Replace(was, "- [ ] code", "- [x] code", 1), false},
		{"ticked, unticked and ticked again", ToggleNthCheckbox(ToggleNthCheckbox(ticked, 1, nil, true, at, "", noProblem(t)), 1, nil, true, at.Add(time.Hour), "bob", noProblem(t)), true},
		{"a done stamp typed away, the box left ticked", strings.Replace(was, " <!--t:2026-01-01T10:00:00 d:2026-01-02T10:00:00-->", " <!--t:2026-01-01T10:00:00-->", 1), false},
		{"a created stamp typed away, no tick", strings.Replace(was, " <!--t:2026-01-01T10:00:00 d:2026-01-02T10:00:00-->", "", 1), false},
		{"a hard break typed on a task line", strings.Replace(was, "- [ ] a\n", "- [ ] a  \n", 1), false},
		{"a stamp typed onto a line not ticked", strings.Replace(was, "- [ ] a\n", "- [ ] a <!--d:2026-01-01T10:00:00-->\n", 1), false},
		{"a name typed into a tick's stamp", strings.Replace(ticked, " by:anna", " by:anna x", 1), false},
		{"a tick's stamp typed differently", strings.Replace(ToggleNthCheckbox(was, 0, nil, true, at, "", noProblem(t)), "<!--d:", "<!-- d:", 1), false},
	} {
		if got := OnlyTicksApart(was, c.now, noProblem(t)); got != c.want {
			t.Errorf("%s: %v, want %v (%q)", c.name, got, c.want, c.now)
		}
	}
}

// Asked for a state, a box is made so; one that is so already, ticked with
// an x or an X, keeps its text, its stamp too.
func TestToggleNthCheckboxToAState(t *testing.T) {
	t.Parallel()
	yes, no := true, false
	open, ticked := "- [ ] a\n", "- [x] a <!--d:"+at.Format("2006-01-02T15:04:05")+" by:anna-->\n"
	for _, c := range []struct {
		was  string
		on   *bool
		want string
	}{
		{open, &yes, ticked}, {ticked, &yes, ticked}, {ticked, &no, open}, {open, &no, open},
		{"- [X] a\n", &yes, "- [X] a\n"}, {"- [X] a\n", &no, open},
		{open, nil, ticked}, {ticked, nil, open},
	} {
		by := "anna"
		if c.was == ticked {
			by = "bob" // a tick already there stays anna's
		}
		if got := ToggleNthCheckbox(c.was, 0, c.on, true, at, by, noProblem(t)); got != c.want {
			t.Errorf("%q made %q, want %q", c.was, got, c.want)
		}
	}
}
