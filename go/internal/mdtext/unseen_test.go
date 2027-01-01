package mdtext

import (
	"slices"
	"testing"
)

func TestShownParts(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		line string
		want []ShownPart
	}{
		"empty":                    {"", nil},
		"all shows":                {"\t- a b, ü, 日本, e\u0301, \u05e9\u05b8, 👍 \ufffd", []ShownPart{{"\t- a b, ü, 日本, e\u0301, \u05e9\u05b8, 👍 \ufffd", ""}}},
		"in the middle":            {"a\u200bb", []ShownPart{{"a", ""}, {"\u200b", "U+200B"}, {"b", ""}}},
		"at both ends":             {"\ufeffab\u00ad", []ShownPart{{"\ufeff", "U+FEFF"}, {"ab", ""}, {"\u00ad", "U+00AD"}}},
		"each for itself":          {"\u200b\u200b", []ShownPart{{"\u200b", "U+200B"}, {"\u200b", "U+200B"}}},
		"bidi":                     {"\u202ea\u2066\u200f", []ShownPart{{"\u202e", "U+202E"}, {"a", ""}, {"\u2066", "U+2066"}, {"\u200f", "U+200F"}}},
		"tags":                     {"\U000e0001\U000e0041", []ShownPart{{"\U000e0001", "U+E0001"}, {"\U000e0041", "U+E0041"}}},
		"variation selectors":      {"\ufe0f\U000e0100", []ShownPart{{"\ufe0f", "U+FE0F"}, {"\U000e0100", "U+E0100"}}},
		"ignorable marks, letters": {"\u034f\u3164", []ShownPart{{"\u034f", "U+034F"}, {"\u3164", "U+3164"}}},
		"control characters":       {"\x00\x1b\x7f\u0085", []ShownPart{{"\x00", "U+0000"}, {"\x1b", "U+001B"}, {"\x7f", "U+007F"}, {"\u0085", "U+0085"}}},
		"line ends":                {"a\rb\r\n", []ShownPart{{"a", ""}, {"\r", "U+000D"}, {"b", ""}, {"\r", "U+000D"}, {"\n", "U+000A"}}},
		"line separators":          {"\u2028\u2029", []ShownPart{{"\u2028", "U+2028"}, {"\u2029", "U+2029"}}},
		"blanks like a space":      {"\u00a0\u3000\u2800", []ShownPart{{"\u00a0", "U+00A0"}, {"\u3000", "U+3000"}, {"\u2800", "U+2800"}}},
		"private, unassigned":      {"\ue000\uffff", []ShownPart{{"\ue000", "U+E000"}, {"\uffff", "U+FFFF"}}},
		"bytes that are no text":   {"a\xff\xe2\x80", []ShownPart{{"a", ""}, {"\xff", "0xFF"}, {"\xe2", "0xE2"}, {"\x80", "0x80"}}},
	} {
		if got := ShownParts(c.line); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
