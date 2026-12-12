package storage

import (
	"errors"
	"testing"
)

// NamedTwice refuses a landing that names one path twice, as a write's
// Rel or a move's From, and lets one through where each path is named
// once.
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
