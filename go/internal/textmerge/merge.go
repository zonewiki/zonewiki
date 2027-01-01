// Package textmerge: the three-way merge of two texts made from one
// (Merge3), as git merge-file merges them but for lines both only added
// at one place, which it keeps both, for every wiki, with git or without:
// the editor's and the assistants' saves onto a page changed meanwhile;
// and two texts of no common base marked as one (Mark2); and the diff of
// two texts with every line of both (DiffLines). A leaf: it imports of
// Zonewiki only textdiff, whose edit script it walks, and its merges are
// held to git merge-file by its tests.
//
// How it merges, as git's xdiff merge (xmerge.c) does at the level
// merge-file asks for (zealous, alnum): each side diffed against the base
// (textdiff's script); the hunks of both walked in order, those of one
// side alone taken, two that overlap or touch a conflict (the same change
// on both sides taken once); each conflict's two sides diffed in turn and
// only the lines they differ in kept as conflicts; conflicts at most
// three lines apart, or apart only by lines with no ASCII letter or digit,
// joined into one. Then, unlike git, a conflict with no line of the base
// in it (both sides only added there) is not refined but written as
// theirs' lines and mine's after them, no conflict (write, added).
package textmerge

import (
	"errors"
	"slices"
	"strings"
	"zonewiki/internal/textdiff"
)

// ErrBinary: a text git takes for binary (a NUL byte in its first 8000),
// which git merge-file refuses to merge.
var ErrBinary = errors.New("cannot merge binary texts")

// Merge3: the three-way merge of mine and theirs, both made from base, as
// git merge-file -p -L yours -L base -L theirName writes it, but for lines
// both only added at one place (a conflict whose base side is empty, as
// git finds it): those are no clash, theirs' lines are kept whole and
// mine's after them, but for the lines they begin with that theirs' begin
// with too (theirs is the text saved first). Clean where no line
// changed on both sides; otherwise merged holds each conflict
// between "<<<<<<< yours", "=======" and ">>>>>>> theirName" lines, mine
// above, theirs below, a side's last line without "\n" given one before a
// marker. Lines end at "\n", the line ends of every caller's text (a
// page's are "\n": the stores and the doors normalize them); a "\r" is
// part of a line's text, and the markers, and the "\n" given a last line
// before one, are "\n" alone. git decides that per conflict from the
// lines around it and writes "\r\n" where they end so; no caller hands
// "\r\n" line ends. theirName is not empty (git's marker for "" differs
// between its versions). An error (ErrBinary) where a text is binary,
// nothing merged.
func Merge3(mine, base, theirs, theirName string) (merged string, clean bool, err error) {
	return merge3(mine, base, theirs, theirName, true)
}

// merge3: Merge3, and with keepAdded false git merge-file's merge exactly
// (additions at one place a conflict too), the form its tests hold to git.
func merge3(mine, base, theirs, theirName string, keepAdded bool) (merged string, clean bool, err error) {
	if textdiff.Binary(mine) || textdiff.Binary(base) || textdiff.Binary(theirs) {
		return "", false, ErrBinary
	}
	h1, h2 := hunks(textdiff.Changes(base, mine)), hunks(textdiff.Changes(base, theirs))
	switch {
	case len(h1) == 0:
		return theirs, true, nil
	case len(h2) == 0:
		return mine, true, nil
	}
	x1, x2 := lines(mine), lines(theirs)
	merged, clean = finish(walk(h1, h2, len(lines(base)), x1, x2), x1, x2, theirName, keepAdded)
	return merged, clean, nil
}

// Mark2: two whole texts made apart, with no base in common (two drafts
// of other bases), as one text: the lines they share once, each run they
// differ in between markers as Merge3 writes them, mine above, theirs
// below; git merge-file's merge of them from an empty base. clean: they
// are equal, or one is empty (the other then). An error (ErrBinary) where a text is binary.
func Mark2(mine, theirs, theirName string) (merged string, clean bool, err error) {
	if textdiff.Binary(mine) || textdiff.Binary(theirs) {
		return "", false, ErrBinary
	}
	switch {
	case mine == "":
		return theirs, true, nil
	case theirs == "":
		return mine, true, nil
	}
	x1, x2 := lines(mine), lines(theirs)
	merged, clean = finish([]part{{mode: conflict, chg1: len(x1), chg2: len(x2)}}, x1, x2, theirName, false)
	return merged, clean, nil
}

// finish: the merge's parts ps refined, joined and written (Merge3's
// steps after the walk), with keepAdded the conflicts of lines both only
// added kept both, whole (refine, write); clean where no conflict is left.
func finish(ps []part, x1, x2 []string, theirName string, keepAdded bool) (merged string, clean bool) {
	ps = refine(ps, x1, x2, keepAdded)
	ps = join(ps, x1)
	var b strings.Builder
	clean = write(&b, ps, x1, x2, theirName, keepAdded)
	return b.String(), clean
}

// lines: s cut after each "\n", a last line without one kept (textdiff's
// lines, whose script Changes gives).
func lines(s string) []string {
	out := strings.SplitAfter(s, "\n")
	if out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

// hunk: one change of a side against the base (xdiff's xdchange): the
// base's lines [i1, i1+chg1) became the side's [i2, i2+chg2).
type hunk struct{ i1, chg1, i2, chg2 int }

// hunks: the changes of an edit script (ca of the base, cb of the side),
// each run of changed lines between two the texts share one hunk.
func hunks(ca, cb []bool) []hunk {
	var out []hunk
	i, j := 0, 0
	for {
		for i < len(ca) && j < len(cb) && !ca[i] && !cb[j] {
			i, j = i+1, j+1
		}
		if i == len(ca) && j == len(cb) {
			return out
		}
		h := hunk{i1: i, i2: j}
		for i < len(ca) && ca[i] {
			i++
		}
		for j < len(cb) && cb[j] {
			j++
		}
		h.chg1, h.chg2 = i-h.i1, j-h.i2
		out = append(out, h)
	}
}

// What a part of the merge takes (xdiff's xdmerge modes).
const (
	conflict   = 0 // both sides, between markers
	mineOnly   = 1 // mine's lines
	theirsOnly = 2 // theirs' lines
	same       = 4 // a conflict whose sides are equal: mine's lines, as the text between
)

// part: a stretch of the merge: the base's lines [i0, i0+chg0), mine's
// [i1, i1+chg1), theirs' [i2, i2+chg2), and what of them is written.
type part struct {
	mode                         int
	i0, chg0, i1, chg1, i2, chg2 int
}

// walk: the hunks of both sides in the base's order (xdl_do_merge): one
// that ends before the other's starts taken from its side; two that
// overlap or touch a conflict over the lines both cover, unless they are
// the same change, which mine's text between the parts then holds. n0:
// the base's lines; x1, x2: mine's and theirs'.
func walk(h1, h2 []hunk, n0 int, x1, x2 []string) []part {
	var ps []part
	n1, n2 := len(x1), len(x2)
	a, b := 0, 0
	for a < len(h1) && b < len(h2) {
		x, y := h1[a], h2[b]
		if x.i1+x.chg1 < y.i1 {
			ps = add(ps, part{mineOnly, x.i1, x.chg1, x.i2, x.chg2, y.i2 - y.i1 + x.i1, x.chg1})
			a++
			continue
		}
		if y.i1+y.chg1 < x.i1 {
			ps = add(ps, part{theirsOnly, y.i1, y.chg1, x.i2 - x.i1 + y.i1, y.chg1, y.i2, y.chg2})
			b++
			continue
		}
		if x.i1 != y.i1 || x.chg1 != y.chg1 || x.chg2 != y.chg2 || !slices.Equal(x1[x.i2:x.i2+x.chg2], x2[y.i2:y.i2+y.chg2]) {
			ps = add(ps, conflictOf(x, y))
		}
		e1, e2 := x.i1+x.chg1, y.i1+y.chg1
		if e1 >= e2 {
			b++
		}
		if e2 >= e1 {
			a++
		}
	}
	for ; a < len(h1); a++ {
		x := h1[a]
		ps = add(ps, part{mineOnly, x.i1, x.chg1, x.i2, x.chg2, x.i1 + n2 - n0, x.chg1})
	}
	for ; b < len(h2); b++ {
		y := h2[b]
		ps = add(ps, part{theirsOnly, y.i1, y.chg1, y.i1 + n1 - n0, y.chg1, y.i2, y.chg2})
	}
	return ps
}

// conflictOf: the conflict of two hunks that overlap or touch, over the
// base's lines either covers and each side's lines for them.
func conflictOf(x, y hunk) part {
	off := x.i1 - y.i1
	ffo := off + x.chg1 - y.chg1
	p := part{mode: conflict, i0: x.i1, i1: x.i2, i2: y.i2}
	if off > 0 {
		p.i0 -= off
		p.i1 -= off
	} else {
		p.i2 += off
	}
	p.chg0 = x.i1 + x.chg1 - p.i0
	p.chg1 = x.i2 + x.chg2 - p.i1
	p.chg2 = y.i2 + y.chg2 - p.i2
	if ffo < 0 {
		p.chg0 -= ffo
		p.chg1 -= ffo
	} else {
		p.chg2 += ffo
	}
	return p
}

// add: p after ps (xdl_append_merge), joined to the last part where it
// starts within it on mine's side or theirs' (a conflict then, unless
// both take the same side).
func add(ps []part, p part) []part {
	if len(ps) == 0 {
		return append(ps, p)
	}
	m := &ps[len(ps)-1]
	if p.i1 > m.i1+m.chg1 && p.i2 > m.i2+m.chg2 {
		return append(ps, p)
	}
	if p.mode != m.mode {
		m.mode = conflict
	}
	m.chg0 = p.i0 + p.chg0 - m.i0
	m.chg1 = p.i1 + p.chg1 - m.i1
	m.chg2 = p.i2 + p.chg2 - m.i2
	return ps
}

// refine: each conflict with lines on both sides cut to the lines its
// sides differ in (xdl_refine_conflicts): its two sides diffed, each hunk
// of that a conflict, the lines they share between them left to mine's
// text; one whose sides are equal taken as they are (same). With
// keepAdded a conflict of lines both only added is kept whole (its pieces
// would take a line the two share once and interleave the rest). x1, x2:
// mine's and theirs' lines.
func refine(ps []part, x1, x2 []string, keepAdded bool) []part {
	var out []part
	for _, p := range ps {
		if p.mode != conflict || p.chg1 == 0 || p.chg2 == 0 {
			out = append(out, p)
			continue
		}
		hs := hunks(textdiff.Changes(strings.Join(x1[p.i1:p.i1+p.chg1], ""), strings.Join(x2[p.i2:p.i2+p.chg2], "")))
		if len(hs) == 0 {
			p.mode = same
			out = append(out, p)
			continue
		}
		if keepAdded && p.chg0 == 0 {
			out = append(out, p)
			continue
		}
		for _, h := range hs {
			// The base's lines of a piece are git's too: those of the whole
			// conflict, which no conflict written without the base reads.
			out = append(out, part{conflict, p.i0, p.chg0, p.i1 + h.i1, h.chg1, p.i2 + h.i2, h.chg2})
		}
	}
	return out
}

// join: conflicts joined into one where the lines of mine between them
// are at most three, or none of them holds an ASCII letter or digit
// (xdl_simplify_non_conflicts, alnum: a byte's isalnum, so an "ä" counts
// as none). x1: mine's lines.
func join(ps []part, x1 []string) []part {
	if len(ps) == 0 {
		return ps
	}
	out := []part{ps[0]}
	for _, n := range ps[1:] {
		m := &out[len(out)-1]
		begin, end := m.i1+m.chg1, n.i1
		if m.mode != conflict || n.mode != conflict || end-begin > 3 && anyAlnum(x1[begin:end]) {
			out = append(out, n)
			continue
		}
		m.chg0 = n.i0 + n.chg0 - m.i0
		m.chg1 = n.i1 + n.chg1 - m.i1
		m.chg2 = n.i2 + n.chg2 - m.i2
	}
	return out
}

// anyAlnum: a line of ls holds an ASCII letter or digit.
func anyAlnum(ls []string) bool {
	for _, l := range ls {
		for i := 0; i < len(l); i++ {
			if c := l[i]; 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' {
				return true
			}
		}
	}
	return false
}

// write: the merge into b (xdl_fill_merge_buffer): mine's lines between
// the parts, each part's side, each conflict between its markers; true
// where there was no conflict. With keepAdded a conflict over no line of
// the base (both sides only added there, left whole by refine) is no
// conflict: theirs' lines, then mine's (added). x1, x2: mine's and
// theirs' lines.
func write(b *strings.Builder, ps []part, x1, x2 []string, theirName string, keepAdded bool) (clean bool) {
	clean = true
	i := 0
	for _, p := range ps {
		switch {
		case p.mode == same:
			continue
		case p.mode == conflict && keepAdded && p.chg0 == 0:
			added(b, p, x1[i:p.i1], x1, x2)
		case p.mode == conflict:
			clean = false
			copyLines(b, x1[i:p.i1], false)
			b.WriteString("<<<<<<< yours\n")
			copyLines(b, x1[p.i1:p.i1+p.chg1], true)
			b.WriteString("=======\n")
			copyLines(b, x2[p.i2:p.i2+p.chg2], true)
			b.WriteString(">>>>>>> " + theirName + "\n")
		case p.mode == mineOnly:
			copyLines(b, x1[i:p.i1+p.chg1], false)
		case p.mode == theirsOnly:
			copyLines(b, x1[i:p.i1], false)
			copyLines(b, x2[p.i2:p.i2+p.chg2], false)
		}
		i = p.i1 + p.chg1
	}
	copyLines(b, x1[i:], false)
	return clean
}

// added: the conflict p of lines both sides only added, after the lines
// before it: theirs' lines whole, then mine's but for the lines they
// begin with that theirs' begin with too (a line's text, its "\n" aside),
// written once; any other line the two share is written in each. Theirs'
// last line, which lacks a line end only as theirs' last, is given its
// text's (eol of theirs' first line) where mine's lines go on after it
// or the last of the lines they share has one in mine.
func added(b *strings.Builder, p part, before, x1, x2 []string) {
	mine, theirs := x1[p.i1:p.i1+p.chg1], x2[p.i2:p.i2+p.chg2]
	k := 0
	for k < len(mine) && k < len(theirs) && strings.TrimSuffix(mine[k], "\n") == strings.TrimSuffix(theirs[k], "\n") {
		k++
	}
	copyLines(b, before, false)
	copyLines(b, theirs, false)
	if last := theirs[len(theirs)-1]; !strings.HasSuffix(last, "\n") && (k < len(mine) || strings.HasSuffix(mine[k-1], "\n")) {
		b.WriteString(eol(x2[0]))
	}
	copyLines(b, mine[k:], false)
}

// eol: the line end of l, "\r\n" where it ends so, else "\n".
func eol(l string) string {
	if strings.HasSuffix(l, "\r\n") {
		return "\r\n"
	}
	return "\n"
}

// copyLines: ls into b, a "\n" after the last where it has none and nl
// says so (a side before a marker).
func copyLines(b *strings.Builder, ls []string, nl bool) {
	for _, l := range ls {
		b.WriteString(l)
	}
	if nl && len(ls) > 0 && !strings.HasSuffix(ls[len(ls)-1], "\n") {
		b.WriteByte('\n')
	}
}
