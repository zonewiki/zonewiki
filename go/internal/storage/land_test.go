package storage

import (
	"errors"
	"io"
	"strings"
	"testing"
)

// NamedTwice refuses a landing that names one path twice in a segment
// (the writes up to a Durable one, and after it), as a write's Rel or a
// move's From, and lets one through where each path is named once in
// each segment.
func TestNamedTwiceRefusesAPathNamedByTwoWrites(t *testing.T) {
	text := "x"
	cases := []struct {
		name string
		ws   []Write
		bad  bool
	}{
		{"none", nil, false},
		{"each once", []Write{{Rel: "a.md", Text: &text}, {Rel: "b.md", From: "c.md"}, {Rel: "d.md"}}, false},
		{"two texts", []Write{{Rel: "a.md", Text: &text}, {Rel: "a.md", Text: &text}}, true},
		{"a move onto its own source", []Write{{Rel: "a.md", From: "a.md"}}, true},
		{"a text on a move's target", []Write{{Rel: "b.md", From: "a.md"}, {Rel: "b.md", Text: &text}}, true},
		{"a removal of a move's source", []Write{{Rel: "b.md", From: "a.md"}, {Rel: "a.md"}}, true},
		{"once in each segment", []Write{{Rel: "a.md", Text: &text}, {Rel: "b.md", Text: &text, Durable: true}, {Rel: "a.md", Text: &text}, {Rel: "c.md", From: "b.md"}}, false},
		{"twice before a barrier", []Write{{Rel: "a.md", Text: &text}, {Rel: "a.md", Text: &text, Durable: true}}, true},
		{"twice after a barrier", []Write{{Rel: "b.md", Text: &text, Durable: true}, {Rel: "a.md", Text: &text}, {Rel: "c.md", From: "a.md"}}, true},
	}
	for _, c := range cases {
		err := NamedTwice(c.ws)
		if c.bad != (err != nil) {
			t.Errorf("%s: NamedTwice = %v", c.name, err)
		}
		if err != nil && !errors.Is(err, ErrBadName) {
			t.Errorf("%s: %v is not ErrBadName", c.name, err)
		}
	}
}

// LeadsThroughAWrite refuses a landing where a write lies under a file
// another names (a text, a body, a move's place, a removal), in either
// order, and lets one through where it is merely beside.
func TestLeadsThroughAWriteRefusesAFileUnderOneWrittenWithIt(t *testing.T) {
	text := "x"
	cases := []struct {
		name string
		ws   []Write
		bad  bool
	}{
		{"beside", []Write{{Rel: "a", Text: &text}, {Rel: "ab/c.md", Text: &text}}, false},
		{"under a removal", []Write{{Rel: "a"}, {Rel: "a/c.md", Text: &text}}, true},
		{"a removal under one", []Write{{Rel: "a/c.md", Text: &text}, {Rel: "a"}}, true},
		{"under a text", []Write{{Rel: "a", Text: &text}, {Rel: "a/b/c.md", Text: &text}}, true},
		{"over its folder", []Write{{Rel: "a/c.md", Text: &text}, {Rel: "a", Text: &text}}, true},
		{"under a move's place", []Write{{Rel: "a", From: "z"}, {Rel: "a/c.md"}}, true},
	}
	for _, c := range cases {
		err := LeadsThroughAWrite(c.ws)
		if c.bad != errors.Is(err, ErrBadName) || !c.bad && err != nil {
			t.Errorf("%s: LeadsThroughAWrite = %v", c.name, err)
		}
	}
}

// Removes: a write with no text, no body and no move takes its rel away;
// any of them makes it no removal.
func TestWriteRemovesOnlyWithNothingToPut(t *testing.T) {
	text := "x"
	body := func(io.Writer) error { return nil }
	for _, c := range []struct {
		w    Write
		want bool
	}{{Write{Rel: "a"}, true}, {Write{Rel: "a", Text: &text}, false}, {Write{Rel: "a", Body: body}, false}, {Write{Rel: "a", From: "b"}, false}} {
		if c.w.Removes() != c.want {
			t.Errorf("%+v: Removes %v", c.w, !c.want)
		}
	}
}

// A StoppedError is what stopped the change to errors.Is, and in the log.
func TestStoppedErrorIsWhatStoppedIt(t *testing.T) {
	if err := error(&StoppedError{Why: LeftOldChanged, Err: ErrChanged}); !errors.Is(err, ErrChanged) || err.Error() != ErrChanged.Error() {
		t.Errorf("%v isn't %v", err, ErrChanged)
	}
}

// A MarkedError names the file and both ways its mark is taken off; of a file
// git holds nothing of it names no mark, as there is none to take off.
func TestMarkedErrorSaysHowTheMarkIsTakenOff(t *testing.T) {
	said := (&MarkedError{Rel: "main/a.md"}).Error()
	for _, want := range []string{"main/a.md", "--no-assume-unchanged", "--no-skip-worktree"} {
		if !strings.Contains(said, want) {
			t.Errorf("%q, want %q in it", said, want)
		}
	}
	said = (&MarkedError{Rel: "main/a.md", Untracked: true}).Error()
	if !strings.Contains(said, "main/a.md") || !strings.Contains(said, ".gitignore") || strings.Contains(said, "update-index") {
		t.Errorf("%q, want the file and why git keeps nothing of it, no mark", said)
	}
}
