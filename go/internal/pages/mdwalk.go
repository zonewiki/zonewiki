// One reading of a page's text (code masked) for all that ask about its
// markdown links (mdRefs): what each "](" and "]:" needs of the text
// around it is looked up here, read once, so that a walk costs in
// proportion to the text however its links nest or its lines run.

package pages

import (
	"cmp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
	"zonewiki/internal/render"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// mdWalk: the text s and what was read of it. Asked of the "](" and "]:"
// in the order they come (line, opener); the rest in any order.
type mdWalk struct {
	s       string
	bare    []int32      // by position: where a destination without "<" from there ends (bareEnds)
	line    mdLine       // the line asked of last
	angle   nextByte     // the next ">" not escaped, or line end
	tails   map[int]int  // linkTail by where it begins
	defs    map[int]bool // defCloses by the destination's end
	open    []int        // the "["s not closed before read, in their paragraph
	read    int          // how far open is read
	written bool         // whether read's line holds more than blanks before it
	blank   [2]int       // the blank line found last (blankLineIn), and from where it was searched
}

func newMdWalk(s string) *mdWalk {
	return &mdWalk{s: s, bare: bareEnds(s), line: mdLine{end: -1}, tails: map[int]int{}, defs: map[int]bool{}, blank: [2]int{-1, 0}}
}

// bareEnds: for each position in s where the destination without "<"
// from there ends: at a space, or at a ")" that closes none opened in it,
// a backslash before ASCII punctuation taking that character along. Read
// from the end: past a "(" it goes on where what follows its ")" ends.
func bareEnds(s string) []int32 {
	ends := make([]int32, len(s)+1)
	ends[len(s)] = int32(len(s))
	slashes := len(s) + 1 // where the backslashes before i begin
	for i := len(s) - 1; i >= 0; i-- {
		if i <= slashes {
			slashes = len(strings.TrimRight(s[:i], `\`))
		}
		escaped := (i-slashes)%2 == 1
		switch c := s[i]; {
		case mdSpace(c) || c == ')' && !escaped:
			ends[i] = int32(i)
		case c == '\\' && i+1 < len(s) && mdPunct(s[i+1]) && !escaped:
			ends[i] = ends[i+2]
		case c == '(' && !escaped:
			ends[i] = ends[i+1]
			if closer := int(ends[i+1]); closer < len(s) && s[closer] == ')' {
				ends[i] = ends[closer+1]
			}
		default:
			ends[i] = ends[i+1]
		}
	}
	return ends
}

// nextByte: the next of some bytes from a position, kept from one asking
// to the next: positions asked in order read a text once.
type nextByte struct{ from, at int }

// next: the first position from p that find (given where to begin) finds;
// kept where p is between the last asked and what was found for it.
func (n *nextByte) next(p int, find func(p int) int) int {
	if n.at == 0 || p < n.from || p > n.at {
		n.from, n.at = p, find(p)
	}
	return n.at
}

// destination: the destination that follows p (just past a "](" or a
// "]:") as goldmark's parseLinkDestination reads it, escapes kept, as the
// render resolves it: past spaces and line ends (and a quote's ">" on the
// next line), the text in "<…>" on one line, else a run up to a space or
// a ")" that closes none opened in it (bareEnds). ok false: none there.
func (w *mdWalk) destination(p int) (start, end int, ok bool) {
	p = skipMdSpace(w.s, p)
	if p == len(w.s) || w.s[p] != '<' {
		end = int(w.bare[p])
		return p, end, end > p
	}
	end = w.angle.next(p+1, func(i int) int {
		for i < len(w.s) && w.s[i] != '\n' && (w.s[i] != '>' || escapedAt(w.s, i)) {
			i++
		}
		return i
	})
	if end == len(w.s) || w.s[end] != '>' {
		return 0, 0, false
	}
	return p + 1, end, end > p+1
}

// linkCloses: whether the link whose "](" is at i ends as goldmark's
// parseLink reads one: a ")" after its destination (which ends at end;
// ok: there is one) and a title, either of them there or not, in the same
// paragraph.
func (w *mdWalk) linkCloses(i, end int, ok bool) bool {
	p := i + 2
	if ok {
		p = end
	}
	tail, read := w.tails[p]
	if !read {
		tail = linkTail(w.s, p)
		w.tails[p] = tail
	}
	return tail < len(w.s) && w.s[tail] == ')' && !w.blankLineIn(i, tail)
}

// linkTail: where what follows a link's destination ending at p ends, its
// ")" expected there: past an angle destination's ">" (a plain one takes a
// ">" along) and a title.
func linkTail(s string, p int) int {
	if p < len(s) && s[p] == '>' {
		p++
	}
	p = skipMdSpace(s, p)
	if p < len(s) && strings.IndexByte("\"'(", s[p]) >= 0 {
		p, _ = linkTitleEnd(s, p)
		p = skipMdSpace(s, p)
	}
	return p
}

// blankLineIn: whether s[from:to] holds a line with nothing in it (a
// quote's ">" aside: blankLineRE), which ends a paragraph and so any link
// begun in it. from asked in order.
func (w *mdWalk) blankLineIn(from, to int) bool {
	if w.blank[0] < from && w.blank[0] < len(w.s) {
		w.blank = [2]int{len(w.s), len(w.s) + 1}
		if m := blankLineRE.FindStringIndex(w.s[from:]); m != nil {
			w.blank = [2]int{from + m[0], from + m[1]}
		}
	}
	return w.blank[1] <= to
}

// defCloses: defEnds of the destination ending at end, and, where titled,
// what begins a title on its line closes it (defTitleCloses); titled the
// same for all asked of w.
func (w *mdWalk) defCloses(end int, titled bool) bool {
	closes, read := w.defs[end]
	if !read {
		closes = defEnds(w.s, end) && (!titled || defTitleCloses(w.s, end))
		w.defs[end] = closes
	}
	return closes
}

// mdLine: a line of a text as refDefLabel and taskBox read it: its end;
// label, the "[" a reference definition's label would begin at (-1:
// none); text, the first byte of that label not blank; bracket, the first
// "[" or "]" in it not escaped (the line's end: none); box, the "]" of a
// list item's ticked box (-1: none).
type mdLine struct{ end, label, text, bracket, box int }

// readMdLine: the line of s that starts at start.
func readMdLine(s string, start int) mdLine {
	l := mdLine{end: len(s), label: -1, box: -1}
	if n := strings.IndexByte(s[start:], '\n'); n >= 0 {
		l.end = start + n
	}
	box := strings.TrimLeft(s[start:l.end], " >")
	if n := listMarker(box); n > 0 {
		box = strings.TrimLeft(box[n:], " ")
		if strings.HasPrefix(box, "[x") || strings.HasPrefix(box, "[X") {
			l.box = l.end - len(box) + len("[x")
		}
	}
	line := s[start:l.end]
	for {
		t := strings.TrimLeft(line, " ")
		if len(line)-len(t) > 3 {
			return l
		}
		line = t
		if strings.HasPrefix(line, ">") {
			line = line[1:]
		} else if n := listMarker(line); n > 0 {
			line = line[n:]
		} else {
			break
		}
	}
	if !strings.HasPrefix(line, "[") || strings.HasPrefix(line, "[^") {
		return l
	}
	l.label = l.end - len(line)
	l.text = l.end - len(strings.TrimSpace(line[1:]+"]")) + 1
	for l.bracket = l.label + 1; l.bracket < l.end; l.bracket++ {
		if c := s[l.bracket]; (c == '[' || c == ']') && !escapedAt(s, l.bracket) {
			break
		}
	}
	return l
}

// lineOf: the line i is on.
func (w *mdWalk) lineOf(i int) mdLine {
	for i > w.line.end {
		w.line = readMdLine(w.s, w.line.end+1)
	}
	return w.line
}

// taskBox: whether the "]" at i, a definition's label's end
// (refDefLabel), closes a list item's ticked box ("- [x]").
func (w *mdWalk) taskBox(i int) bool { return w.lineOf(i).box == i }

// refDefLabel: whether the "]" at i ends a reference definition's
// label: "[" at its line's start, after up to 3 spaces (and a quote's
// ">"s or a list item's marker, each with up to 3 spaces after it: a
// definition in a list item is one too, the render having no task boxes),
// the label not blank, no "[" or "]" in it unescaped, not a footnote's
// ("[^").
func (w *mdWalk) refDefLabel(i int) bool {
	l := w.lineOf(i)
	return l.label >= 0 && l.text < i && i <= l.bracket
}

// opener: where the "[" is that the "]" at i closes (as opens reads it)
// in its paragraph; -1: none.
func (w *mdWalk) opener(i int) int {
	for ; w.read < i; w.read++ {
		switch c := w.s[w.read]; {
		case c == '\n':
			if !w.written {
				w.open = w.open[:0] // a blank line: another paragraph
			}
			w.written = false
			continue
		case c == ' ' || c == '\t':
			continue
		case (c == '[' || c == ']') && escapedAt(w.s, w.read):
		case c == '[':
			w.open = append(w.open, w.read)
		case c == ']' && len(w.open) > 0:
			w.open = w.open[:len(w.open)-1]
		}
		w.written = true
	}
	if len(w.open) == 0 {
		return -1
	}
	return w.open[len(w.open)-1]
}

// uploadsThere: what a text's addresses ask of the files there: exists
// (SpacedUploadLinks's), whether target names one (nil: not known), and
// longer, whether one's name may begin with target's and go on, so that
// only then a longer one is asked for (nil: always).
type uploadsThere struct{ exists, longer func(target string) bool }

// goesOn: whether a longer name than target's may be there (longer).
func (t uploadsThere) goesOn(target string) bool { return t.longer == nil || t.longer(target) }

// uploadNames: names of files as foldUploadName spells them, sorted so
// (newUploadNames); nil: not known.
type uploadNames []string

// newUploadNames: the uploadNames of names, none of them where nil.
func newUploadNames(names []string) uploadNames {
	folded := make(uploadNames, len(names))
	for i, name := range names {
		folded[i] = foldUploadName(name)
	}
	slices.Sort(folded)
	return folded
}

// foldUploadName: name spelled so that two names a file system may take
// for one (a Mac's: letter case, an accent as its own character or not)
// are the same.
func foldUploadName(name string) string {
	return cases.Fold().String(norm.NFD.String(name))
}

// goOn: whether one of them may begin with name and go on, on any file
// system: one too many only has a longer name asked for that isn't there.
// name may stop within a letter, at a byte of its percent-encoding or
// between two accents, which may come in another order in a file's: that
// byte and the accents at its end are left out.
func (n uploadNames) goOn(name string) bool {
	if i := strings.IndexRune(name, utf8.RuneError); i >= 0 {
		name = name[:i]
	}
	name = foldUploadName(strings.TrimRightFunc(norm.NFD.String(name), unicode.IsMark))
	i := sort.Search(len(n), func(i int) bool { return n[i] > name })
	return n == nil || i < len(n) && strings.HasPrefix(n[i], name)
}

// longerNames: uploadsThere's longer by the names in each folder an
// address names (host: the wiki's own). A name is asked for decoded and
// as written, which it is read as where what follows can't be decoded
// ("a%20b 5% x"); what is no address yet may go on to one.
func longerNames(host string, in func(folder string) uploadNames) func(target string) bool {
	return func(target string) bool {
		r, ok := parseUploadRef(target, host)
		if !ok {
			return true
		}
		names := in(r.Folder)
		return names.goOn(r.File) || names.goOn(target[strings.LastIndexByte(target, '/')+1:])
	}
}

// wordsWalk: the text s as addresses written out in it are read
// (wordsAddress, viewedURLs): the values of its tags' attributes, sorted;
// what it asks of the files there; and where each of some texts comes
// next (nextByte).
type wordsWalk struct {
	s      string
	values []render.AttrValue
	there  uploadsThere
	next   map[string]*nextByte
}

// valueEnd: the end of the attribute's value i is in, the text's for one
// in none.
func (f *wordsWalk) valueEnd(i int) int {
	n := sort.Search(len(f.values), func(n int) bool { return f.values[n].Start > i })
	if n > 0 && f.values[n-1].End > i {
		return f.values[n-1].End
	}
	return len(f.s)
}

// find: the start of the next what from p; the text's end: none.
func (f *wordsWalk) find(what string, p int) int {
	if f.next[what] == nil {
		f.next[what] = &nextByte{}
	}
	return f.next[what].next(p, func(p int) int {
		if i := strings.Index(f.s[p:], what); i >= 0 {
			return p + i
		}
		return len(f.s)
	})
}

// maxWordsName: the most bytes past an address's first word that are read
// for a longer name (longerAddress), as place's maxSpacedName of a link's:
// a file system's 255 of a name, some of them percent-encoded.
const maxWordsName = 1024

// longerAddress: where the address at start in the text, read up to end,
// ends as the longest name on its line, in its attribute's value, that is a file's ("My
// Deck.pdf" for "My", "Bob's.pdf" for "Bob"), each up to no letter or
// digit; end where none is longer, or a ?query or a #fragment ends the
// name. A name goes on past blanks, quotes and parentheses, never past a
// "/", an angle bracket or into another link.
func (f *wordsWalk) longerAddress(start, end int) int {
	s := f.s[:f.valueEnd(start)]
	if f.there.exists == nil || strings.ContainsAny(s[start:end], "?#") || !f.there.goesOn(s[start:end]) {
		return end
	}
	from := end
	for i := from; i <= from+maxWordsName; {
		r, size := utf8.DecodeRuneInString(s[i:])
		if i > from && !unicode.IsLetter(r) && !unicode.IsDigit(r) && !mdSpace(s[i-1]) {
			if f.there.exists(s[start:i]) {
				end = i
			}
			if !f.there.goesOn(s[start:i]) {
				break
			}
		}
		if size == 0 || strings.ContainsRune("\n/<>?#", r) || strings.HasPrefix(s[i:], "](") {
			break
		}
		i += size
	}
	return end
}

// unmarkedAddress: where the address at start in the text, its first word
// up to end, ends as the longest name that is a file's with some or none
// of the punctuation at the word's end, a sentence's ("a.png" for
// "a.png."; not of an escape's "\\"); end where none is.
func (f *wordsWalk) unmarkedAddress(start, end int) int {
	name := start + strings.LastIndexByte(f.s[start:end], '/') + 1
	marks := name + len(strings.TrimRightFunc(f.s[name:end], func(r rune) bool { return unicode.IsPunct(r) && r != '\\' }))
	if f.there.exists == nil || marks == end || strings.ContainsAny(f.s[name:end], "?#") {
		return end
	}
	longest := end
	for i := marks; i <= min(end, name+maxWordsName); {
		if f.there.exists(f.s[start:i]) {
			longest = i
		}
		if i == end || !f.there.goesOn(f.s[start:i]) {
			break
		}
		_, size := utf8.DecodeRuneInString(f.s[i:])
		i += size
	}
	return longest
}

// textSpans: parts of a text (start, end), sorted by their start, and how
// far those up to each go.
type textSpans struct {
	spans [][2]int
	reach []int
}

func newTextSpans(spans [][2]int) textSpans {
	slices.SortFunc(spans, func(a, b [2]int) int { return cmp.Compare(a[0], b[0]) })
	reach, far := make([]int, len(spans)), 0
	for i, s := range spans {
		far = max(far, s[1])
		reach[i] = far
	}
	return textSpans{spans, reach}
}

// overlap: whether one of them has a byte of start to end.
func (t textSpans) overlap(start, end int) bool {
	n := sort.Search(len(t.spans), func(i int) bool { return t.spans[i][0] >= end })
	return n > 0 && t.reach[n-1] > start
}

// hold: whether start to end is all in one of them.
func (t textSpans) hold(start, end int) bool {
	n := sort.Search(len(t.spans), func(i int) bool { return t.spans[i][0] > start })
	return n > 0 && t.reach[n-1] >= end
}
