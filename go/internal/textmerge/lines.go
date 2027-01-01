package textmerge

import (
	"strings"
	"zonewiki/internal/textdiff"
)

// Change: what a diff says of a line (Line).
type Change byte

// The changes of a line.
const (
	Kept    Change = ' ' // in both texts
	Removed Change = '-' // in the old one alone
	Added   Change = '+' // in the new one alone
)

// Line: a line of a diff of two texts (DiffLines).
type Line struct {
	Change Change
	// Text: the line without the "\n" that ends it; a "\r" before that is
	// still in it.
	Text string
	// Unended: no "\n" ends it: the last line of a text that stops there.
	Unended bool
}

// DiffLines: every line of before and of after, in order, as kept, removed or
// added (where lines were changed, the removed ones first): the whole of
// both, nothing folded or left out, for one who is to agree to a change and
// must see all of it. The lines that aren't added are before, those that
// aren't removed after, to the byte.
//
// Only "\n" ends a line. Texts that differ at all differ in a line here: in
// "\r\n" against "\n" by the "\r" in Text, in a missing last line break by
// Unended, so whoever shows a line shows both (mdtext.ShownParts marks the
// "\r"). An empty text has no lines, one of "\n" alone has one, empty. A
// text git takes for binary is cut in lines as any other.
//
// What it costs: a Line for each line of both, and textdiff's time: for two
// texts of 15 MB (a page may have 16) under a second where they share no
// line, seconds where they hold the same lines in another order, and the
// more the fewer kinds of line there are (16 s for 1.6 million lines of 50
// kinds).
func DiffLines(before, after string) []Line {
	x, y := lines(before), lines(after)
	out := make([]Line, 0, max(len(x), len(y)))
	put := func(c Change, ls []string) {
		for _, l := range ls {
			text, ended := strings.CutSuffix(l, "\n")
			out = append(out, Line{c, text, !ended})
		}
	}
	at := 0
	for _, h := range hunks(textdiff.Changes(before, after)) {
		put(Kept, x[at:h.i1])
		put(Removed, x[h.i1:h.i1+h.chg1])
		put(Added, y[h.i2:h.i2+h.chg2])
		at = h.i1 + h.chg1
	}
	put(Kept, x[at:])
	return out
}
