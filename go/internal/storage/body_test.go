package storage

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

// BodyRule takes a Body alone (any Size from 0) and refuses it with a
// text, in a move, of a negative Size or in a draft; a write without one
// passes, whatever else it holds, but a Size (never a removal then).
func TestBodyRule(t *testing.T) {
	body := func(io.Writer) error { return nil }
	text := "x"
	for _, w := range []Write{{Rel: "a"}, {Rel: "a", Text: &text}, {Rel: "a", From: "b"}, {Rel: "a", Body: body}, {Rel: "a", Body: body, Size: 9}} {
		if err := BodyRule(w, false); err != nil {
			t.Errorf("%+v: %v", w, err)
		}
	}
	if err := BodyRule(Write{Rel: "a", Text: &text}, true); err != nil {
		t.Errorf("a draft's text: %v", err)
	}
	for name, w := range map[string]Write{
		"with a text": {Rel: "a", Body: body, Text: &text}, "in a move": {Rel: "a", Body: body, From: "b"}, "negative": {Rel: "a", Body: body, Size: -1},
		"missing, a size given": {Rel: "a", Size: 3},
	} {
		if err := BodyRule(w, false); err == nil {
			t.Errorf("a body %s: taken", name)
		}
	}
	if err := BodyRule(Write{Rel: "a", Body: body}, true); err == nil {
		t.Error("a body in a draft: taken")
	}
	if !(Write{Text: &text}).Puts() || !(Write{Body: body}).Puts() || (Write{}).Puts() || (Write{From: "b"}).Puts() {
		t.Error("Puts: a text and a body put, a removal and a move don't")
	}
}

// WriteBody hands on exactly Size bytes: fewer, or more (refused as they
// come, nothing past Size written), are ErrBodySize; Body's own error
// is the answer where the bytes so far fit.
func TestWriteBody(t *testing.T) {
	parts := func(ps ...string) func(io.Writer) error {
		return func(w io.Writer) error {
			for _, p := range ps {
				if _, err := io.WriteString(w, p); err != nil {
					return err
				}
			}
			return nil
		}
	}
	for _, c := range []struct {
		body func(io.Writer) error
		size int64
		want string
		err  bool
	}{
		{parts("ab", "cd"), 4, "abcd", false},
		{parts(), 0, "", false},
		{parts("ab", "c"), 4, "abc", true},
		{parts("ab", "cde"), 4, "ab", true},
		{parts("abcde"), 4, "", true},
	} {
		var b bytes.Buffer
		err := WriteBody(Write{Rel: "a", Body: c.body, Size: c.size}, &b)
		if b.String() != c.want || (err != nil) != c.err || err != nil && !errors.Is(err, ErrBodySize) {
			t.Errorf("Size %d: %q, %v; want %q (an error %v)", c.size, b.String(), err, c.want, c.err)
		}
	}
	own := errors.New("the source failed")
	failing := func(w io.Writer) error { io.WriteString(w, "a"); return own }
	if err := WriteBody(Write{Rel: "a", Body: failing, Size: 4}, io.Discard); !errors.Is(err, own) || errors.Is(err, ErrBodySize) {
		t.Errorf("a Body that fails: %v; want its error", err)
	}
}
