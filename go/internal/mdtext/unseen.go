package mdtext

import (
	"fmt"
	"unicode"
	"unicode/utf8"
)

// Ignorable: r is a code point nobody sees where a text is shown, and no
// control character: Unicode's format characters (Cf: zero width, those that
// turn the direction of text, tags), the variation selectors and the other
// default-ignorable ones (the Hangul fillers). The name rules have the same
// class for themselves (storage's ignorable).
func Ignorable(r rune) bool {
	return unicode.In(r, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}

// ShownPart: a part of a line that shows, or one character of it that
// doesn't (ShownParts).
type ShownPart struct {
	// Text: the part as it is in the line.
	Text string
	// Code: empty for a part that shows; else which character Text is, as
	// "U+200B", or a byte that is no UTF-8 as "0xFF".
	Code string
}

// ShownParts: line cut into the runs of it that show and, each for itself,
// the characters that don't, for one who is to agree to a text and must know
// of all that is in it. The parts' Texts together are line, to the byte; an
// empty line has none.
//
// A space, a tab, letters with their combining marks and U+FFFD itself
// show. What doesn't: what is Ignorable, a control character (a "\r"
// wherever it stands, a "\n" too), U+2028 and U+2029, a byte that is no
// UTF-8; and whatever else Unicode gives no sign of its own (not
// unicode.IsPrint): a blank other than the space, which looks like one, a
// private or an unassigned code point; and U+2800, a sign that is blank.
// An emoji joined of several or with a variation selector comes in parts.
func ShownParts(line string) []ShownPart {
	var out []ShownPart
	from := 0 // where the run that shows begins
	for i := 0; i < len(line); {
		r, n := utf8.DecodeRuneInString(line[i:])
		code := ""
		switch {
		case r == utf8.RuneError && n == 1:
			code = fmt.Sprintf("0x%02X", line[i])
		case r != '\t' && (!unicode.IsPrint(r) || Ignorable(r) || r == '\u2800'):
			code = fmt.Sprintf("%U", r)
		}
		if code != "" {
			if from < i {
				out = append(out, ShownPart{Text: line[from:i]})
			}
			out = append(out, ShownPart{line[i : i+n], code})
			from = i + n
		}
		i += n
	}
	if from < len(line) {
		out = append(out, ShownPart{Text: line[from:]})
	}
	return out
}
