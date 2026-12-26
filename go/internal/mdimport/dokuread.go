// The one reader of a DokuWiki line's text (A DokuWiki in
// docs/spec/editor.md): lex cuts it into tokens, left to right, once; read
// turns a range of them into pieces of markdown (a link's text, a caption or
// a footnote by reading the range in it); join writes the pieces. No output
// is read again, so nothing converted can be taken for DokuWiki's text, nor
// the other way round.

package mdimport

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"zonewiki/internal/mdtext"
)

// ---- tokens ----

type dokuKind uint8

const (
	textTok     dokuKind = iota
	verbatimTok          // a mark of what DokuWiki takes as written (mask)
	monoTok              // ''…''
	linkTok              // [[target| or all of [[target]]
	linkEndTok           // ]]
	mediaTok             // {{target| or all of {{target}}
	mediaEndTok          // }}
	noteTok              // ((
	noteEndTok           // ))
	urlTok               // a bare URL, or an address that starts "www."
	breakTok             // \\ and the blanks after it
	tagTok               // DokuWiki's own <del>, <sup>, <sub>
	signsTok             // two or more of "*", "/" or "_"
)

// dokuTok: a piece of a line; the tokens of a line hold every byte of it
// once, in order.
type dokuTok struct {
	kind dokuKind
	raw  string
	end  int // of a "((": how many tokens on its "))" is, 0 for none
}

// dokuLexer: the state of lex: the line, where it reads (i), where the text
// not yet in a token starts.
type dokuLexer struct {
	s         string
	i, start  int
	toks      []dokuTok
	open      int  // the index in toks of the "((" to be closed, -1 for none
	lastClose int  // where s has its last "))", -1 for none
	page      bool // mask reads the page (endsURL)
}

// lex: s, a line's text or a part of one, as tokens. What a token starts
// with it is, whatever stands in it: a link's or a file's target before
// monospace or a footnote in it, a URL before its "//".
func lex(s string) []dokuTok {
	l := dokuLexer{s: s, open: -1, lastClose: strings.LastIndex(s, "))")}
	for l.i < len(s) {
		if kind, n := l.at(s[l.i]); n > 0 {
			l.put(kind, n)
		} else {
			l.i++
		}
	}
	l.text()
	return l.toks
}

// text puts what was passed over in a token.
func (l *dokuLexer) text() {
	if l.i > l.start {
		l.toks = append(l.toks, dokuTok{raw: l.s[l.start:l.i]})
	}
	l.start = l.i
}

// put puts the n bytes from i in a token, and pairs "((" and "))".
func (l *dokuLexer) put(kind dokuKind, n int) {
	l.text()
	switch kind {
	case noteTok:
		l.open = len(l.toks)
	case noteEndTok:
		l.toks[l.open].end, l.open = len(l.toks)-l.open, -1
	}
	l.i += n
	l.toks = append(l.toks, dokuTok{kind: kind, raw: l.s[l.start:l.i]})
	l.start = l.i
}

// at: the token at i, where c stands, and its length, 0 for text. A URL's
// is found at its ":", i set back to its start.
func (l *dokuLexer) at(c byte) (dokuKind, int) {
	switch c {
	case markOpen[0]:
		return verbatimTok, markLen(l.s[l.i:])
	case '\'':
		return monoTok, l.mono(l.i)
	case '[':
		return linkTok, headLen(l.s[l.i:], ']')
	case '{':
		return mediaTok, headLen(l.s[l.i:], '}')
	case ']':
		return linkEndTok, l.twice("]]")
	case '}':
		return mediaEndTok, l.twice("}}")
	case '(', ')':
		return l.note()
	case ':':
		return urlTok, l.url()
	case 'w':
		return urlTok, l.www()
	case '\\':
		return breakTok, l.lineBreak(l.i)
	case '<':
		return tagTok, keptTagLen(l.s[l.i:])
	case '*', '/', '_':
		return signsTok, l.signs(c)
	}
	return textTok, 0
}

func (l *dokuLexer) twice(sign string) int {
	if strings.HasPrefix(l.s[l.i:], sign) {
		return 2
	}
	return 0
}

// signs: the length of the run of c at i, 0 for one alone.
func (l *dokuLexer) signs(c byte) int {
	n := 1
	for l.i+n < len(l.s) && l.s[l.i+n] == c {
		n++
	}
	if n == 1 {
		return 0
	}
	return n
}

// markLen: the length of mask's mark s starts with, 0 for none.
func markLen(s string) int {
	if !strings.HasPrefix(s, markOpen) {
		return 0
	}
	return strings.Index(s, markClose) + len(markClose)
}

// mono: the length of the monospace at i, to the nearest closing marks, at
// least a character in it; 0 for none.
func (l *dokuLexer) mono(i int) int {
	if i+3 > len(l.s) || l.s[i+1] != '\'' {
		return 0
	}
	n := strings.Index(l.s[i+3:], "''")
	if n < 0 {
		return 0 // so no more than two bytes on: not searched for again and again
	}
	return n + 5
}

// headLen: the length of a link's or a file's markup s starts with, up to
// its text ("[[target|") or all of it ("[[target]]", closed by two of end);
// 0 for none: a bracket or a mark in the target makes it text.
func headLen(s string, end byte) int {
	if len(s) < 3 || s[1] != s[0] {
		return 0
	}
	for i := 2; i < len(s); i++ {
		switch c := s[i]; {
		case c == '|':
			return i + 1
		case c == end && i > 2 && i+1 < len(s) && s[i+1] == end:
			return i + 2
		case c == s[0] || c == end || c == '\n' || c == markOpen[0] && markLen(s[i:]) > 0:
			return 0
		}
	}
	return 0
}

// note: a "((" with a "))" after it, or the "))" that closes the one open.
// One in another, one never closed and an empty one are text.
func (l *dokuLexer) note() (dokuKind, int) {
	switch {
	case l.noteAt(l.i):
		return noteTok, 2
	case l.open >= 0:
		return noteEndTok, l.twice("))")
	}
	return textTok, 0
}

// noteAt: whether a footnote opens at i.
func (l *dokuLexer) noteAt(i int) bool {
	s := l.s[i:]
	return l.open < 0 && l.lastClose >= i+3 && strings.HasPrefix(s, "((") && !strings.HasPrefix(s, "(())")
}

// lineBreak: the length of the "\\" at i that is a line break, with the
// blanks after it: before them, or at the end of the line or the footnote; 0
// for none.
func (l *dokuLexer) lineBreak(i int) int {
	rest, found := strings.CutPrefix(l.s[i:], `\\`)
	if !found {
		return 0
	}
	blanks := len(rest) - len(strings.TrimLeft(rest, " \t"))
	if blanks == 0 && rest != "" && (l.open < 0 || !strings.HasPrefix(rest, "))")) {
		return 0
	}
	return 2 + blanks
}

// keptTagLen: the length of the tag of DokuWiki's own s starts with, bare:
// the HTML the converter writes for it (one with attributes is text).
func keptTagLen(s string) int {
	for _, tag := range [...]string{"<del>", "</del>", "<sup>", "</sup>", "<sub>", "</sub>"} {
		if strings.HasPrefix(s, tag) {
			return len(tag)
		}
	}
	return 0
}

// url: the length of the bare URL whose "://" is at i, i set to its start;
// 0 for none. Its scheme is any word.
func (l *dokuLexer) url() int {
	from := l.i + len("://")
	if !strings.HasPrefix(l.s[l.i:], "://") {
		return 0
	}
	start := l.i
	for start > l.start && (isLetter(l.s[start-1]) || strings.IndexByte("0123456789+.-", l.s[start-1]) >= 0) {
		start--
	}
	for start < l.i && !isLetter(l.s[start]) {
		start++
	}
	if start == l.i {
		return 0
	}
	host := l.userEnd(from)
	n := len(l.address(host))
	if n == 0 {
		return 0
	}
	l.i = start
	return host + n - start
}

// www: the length of the address without a scheme at i ("www.example.com/a"),
// 0 for none: one with a host that ends in a word, not in the middle of
// another address or a word.
func (l *dokuLexer) www() int {
	if !strings.HasPrefix(l.s[l.i:], "www.") || !l.apart() {
		return 0
	}
	from := l.i + len("www.")
	host := strings.TrimRight(l.s[from:l.hostEnd(from)], ".-")
	if dot := strings.LastIndexByte(host, '.'); dot < 1 || !isLetter(host[dot+1]) {
		return 0
	}
	return len(l.address(l.i))
}

// apart: whether an address may start at i: not after what may stand in one,
// but "//" and "__", which are signs of their own.
func (l *dokuLexer) apart() bool {
	if l.i == 0 {
		return true
	}
	switch c := l.s[l.i-1]; c {
	case '/', '_':
		return l.i > 1 && l.s[l.i-2] == c
	case '@', '+', '%', '~', '#', '=', '&':
		return false
	}
	before, _ := utf8.DecodeLastRuneInString(l.s[:l.i])
	return !isHost(before)
}

// isHost: whether r may stand in a host's name: any letter, not only ASCII's,
// but no quote, dash or mark of mask's.
func isHost(r rune) bool {
	return r == '-' || r == '.' || '0' <= r && r <= '9' || unicode.In(r, unicode.L, unicode.M)
}

func isLetter(c byte) bool { return 'a' <= c|0x20 && c|0x20 <= 'z' }

// userEnd: where the user info at i, a URL's after its "://", ends, after its
// "@"; i for none. No "%%" is in it: "//Note://%%…%%" is no URL.
func (l *dokuLexer) userEnd(i int) int {
	end := i
	for ; i < len(l.s) && !l.endsURL(i) && strings.IndexByte("/?#", l.s[i]) < 0 && !strings.HasPrefix(l.s[i:], "%%"); i++ {
		if l.s[i] == '@' {
			end = i + 1
		}
	}
	return end
}

// portRE: a host's port.
var portRE = regexp.MustCompile(`^:[0-9]+`)

// address: the address whose host starts at i, "" for none: after the host
// only a port and a path go on in it. A "//" at its end is italic's.
func (l *dokuLexer) address(i int) string {
	end := l.hostEnd(i)
	end += len(portRE.FindString(l.s[end:]))
	if end < len(l.s) && strings.IndexByte("/?#", l.s[end]) >= 0 {
		for end < len(l.s) && !l.endsURL(end) {
			end++
		}
	}
	return strings.TrimSuffix(bareURLEnd(l.s[i:end]), "//")
}

// hostEnd: where the host at i ends. A "_" in a name is part of it: one of a
// local network may have it.
func (l *dokuLexer) hostEnd(i int) int {
	for i < len(l.s) {
		r, n := utf8.DecodeRuneInString(l.s[i:])
		if r == '_' {
			r, _ = utf8.DecodeRuneInString(l.s[i+1:])
		}
		if !isHost(r) {
			break
		}
		i += n
	}
	return i
}

// endsURL: whether a URL ends at i: at what an autolink can't hold (a blank
// or another control character, an angle bracket), a quote, a bracket, a line
// break, a mark, monospace, a footnote, the end of the footnote it is in.
// For mask also where DokuWiki ends one, a parenthesis, "'", "*", and a table
// cell's border: "%%" after it is taken as written, and its mark ends the URL
// for lex too.
func (l *dokuLexer) endsURL(i int) bool {
	switch c := l.s[i]; c {
	case '\\':
		return l.lineBreak(i) > 0
	case markOpen[0]:
		return markLen(l.s[i:]) > 0
	case '\'':
		return l.page || l.mono(i) > 0
	case '(':
		return l.page || l.noteAt(i)
	case ')':
		// The last two of a run close the footnote; those before them may be
		// the URL's own "("'s (bareURLEnd).
		return l.page || l.open >= 0 && strings.HasPrefix(l.s[i:], "))") && !strings.HasPrefix(l.s[i:], ")))")
	default:
		return c <= ' ' || c == 0x7f || strings.IndexByte(`<>"[]{}`, c) >= 0 || l.page && strings.IndexByte("*|^", c) >= 0
	}
}

// ---- reading ----

// dokuCtx: where a text stands, which says what of it is read (dokuReader's
// token) and what escapes the rest.
type dokuCtx uint8

const (
	runningText dokuCtx = iota // a line's, a list item's, a quote's, a cell's, a footnote's: all is read
	linkText                   // of a link elsewhere: monospace, footnotes, files
	labelText                  // of a link to a page, a wikilink's label: monospace, footnotes
	captionText                // of a file: monospace, footnotes
)

func (c dokuCtx) escape(s string) string {
	switch c {
	case labelText:
		return wikiLabel(s)
	case runningText:
		return escapeText(s)
	}
	return escapeLabel(s)
}

// code: text as a code span after before, the markdown it stands beside: in
// running text no mail address goes from there into it (startsMail). "<wbr>"
// is no sign of one, and nothing to see.
func (c dokuCtx) code(text, before string) string {
	if c == runningText && strings.Contains(text, "@") && startsMail(before) {
		return "<wbr>" + code(text)
	}
	return code(text)
}

type dokuUnitKind uint8

const (
	textUnit  dokuUnitKind = iota // text, not yet escaped
	codeUnit                      // code: its text, not yet a code span
	signUnit                      // one "*", "/" or "_" of two or more
	openUnit                      // bold's, italic's or underline's start
	closeUnit                     // its end
	otherUnit                     // another markup the converter writes, whole
)

// dokuUnit: a piece of what a text becomes.
type dokuUnit struct {
	kind dokuUnitKind
	md   string
}

// dokuReader: the state of read: the units so far, the marks of the
// footnotes in a link's text or a caption, the running text as written, a
// space for each other piece.
type dokuReader struct {
	p     *dokuPage
	c     dokuCtx
	units []dokuUnit
	notes strings.Builder
	plain strings.Builder
}

// inline: a line's text (a list item's, a quote's, a cell's) as markdown,
// the lines of what it holds as written still lines.
func (p *dokuPage) inline(s string) string { return p.running(lex(s)) }

// running: toks, a range of running text, as markdown; the plugins' syntax
// in it is reported.
func (p *dokuPage) running(toks []dokuTok) string {
	r := dokuReader{p: p, c: runningText}
	r.tokens(toks)
	p.plugins(r.plain.String())
	pairSigns(r.units, "*", "**", "**")
	pairSigns(r.units, "/", "*", "*")
	pairSigns(r.units, "_", "<u>", "</u>")
	return joinUnits(r.units, runningText)
}

// read: toks, the text of a link or a file, on one line, and the marks of
// the footnotes in it, which go after the link or the file (in its text
// "[^1]" would stand by the link's own "["). It is units, not markdown: what
// comes out without its link stands beside the units around it.
func (p *dokuPage) read(toks []dokuTok, c dokuCtx) (text []dokuUnit, notes string) {
	r := dokuReader{p: p, c: c}
	r.tokens(toks)
	for i := range r.units {
		r.units[i].md = oneLine(r.units[i].md)
	}
	return r.units, r.notes.String()
}

func (r *dokuReader) tokens(toks []dokuTok) {
	for i := 0; i < len(toks); {
		i += r.token(toks[i:])
	}
}

// token reads what toks starts with, and returns how many of them it was.
func (r *dokuReader) token(toks []dokuTok) int {
	t, running := toks[0], r.c == runningText
	switch {
	case t.kind == verbatimTok:
		r.add(dokuUnit{textUnit, r.p.shown(t.raw)})
	case t.kind == monoTok:
		r.code(t.raw[2 : len(t.raw)-2])
	case t.end > 0:
		r.note(r.p.footnote(toks[1:t.end]))
		return t.end + 1
	case t.kind == linkTok && running:
		return r.link(toks)
	case t.kind == mediaTok && (running || r.c == linkText):
		return r.media(toks)
	case !running:
		r.text(t.raw)
	case t.kind == urlTok:
		r.add(bareURL(t.raw))
	case t.kind == breakTok:
		r.add(dokuUnit{otherUnit, "<br>"})
	case t.kind == tagTok:
		r.add(dokuUnit{otherUnit, t.raw})
	case t.kind == signsTok:
		r.signs(t.raw)
	default:
		r.text(t.raw)
	}
	return 1
}

// add adds units that aren't the running text itself.
func (r *dokuReader) add(units ...dokuUnit) {
	r.units = append(r.units, units...)
	r.plain.WriteByte(' ')
}

// text adds raw as text.
func (r *dokuReader) text(raw string) {
	r.units = append(r.units, dokuUnit{textUnit, raw})
	r.plain.WriteString(raw)
}

func (r *dokuReader) signs(raw string) {
	for i := range len(raw) {
		r.units = append(r.units, dokuUnit{signUnit, raw[i : i+1]})
	}
	r.plain.WriteString(raw)
}

// code adds raw, the text of monospace, what would break a wikilink taken out
// in its label.
func (r *dokuReader) code(raw string) {
	text := oneLine(r.p.shown(raw))
	if r.c == labelText {
		text = mdtext.WikilinkBreakers.ReplaceAllString(text, "")
	}
	r.add(dokuUnit{codeUnit, text})
}

// note adds the marks of footnotes, "" for none.
func (r *dokuReader) note(marks string) {
	if r.c != runningText {
		r.notes.WriteString(marks)
	} else if marks != "" {
		r.add(dokuUnit{otherUnit, marks})
	}
}

// link reads the link toks starts with. A wikilink's text can't hold a
// file: it goes, reported.
func (r *dokuReader) link(toks []dokuTok) int {
	target, text, n := head(toks, linkEndTok, "[]")
	if n == 0 {
		return r.unclosed(target, toks[0])
	}
	c := linkText
	if linksToPage(strings.TrimSpace(target)) {
		c = labelText
	}
	label, notes := r.p.read(text, c)
	ref := r.p.ref(toks[:n], target, label)
	if c == labelText && holdsFile(text) {
		r.p.lost(code(ref.as), "an image as a link's text, is a link")
		ref.text = nil
	}
	r.add(r.p.d.link(r.p.n, ref)...)
	r.note(notes)
	return n
}

// media reads the file toks starts with.
func (r *dokuReader) media(toks []dokuTok) int {
	target, text, n := head(toks, mediaEndTok, "{}")
	if n == 0 {
		return r.unclosed(target, toks[0])
	}
	caption, notes := r.p.read(text, captionText)
	ref := r.p.ref(toks[:n], target, caption)
	if r.c == linkText {
		r.add(r.p.d.media(r.p.n, ref, true)...)
	} else {
		r.add(r.p.media(ref)...)
	}
	r.note(notes)
	return n
}

// unclosed reads t, a link's or a file's markup up to its text that no
// closing brackets follow: they are text, its target read as any other.
func (r *dokuReader) unclosed(target string, t dokuTok) int {
	r.text(t.raw[:2])
	r.tokens(lex(target))
	r.text("|")
	return 1
}

// head: the target of the link or the file toks starts with, the tokens of
// its text, and how many tokens it is, 0 when it isn't closed: when one of
// brackets stands before the closing ones, outside a footnote, monospace and
// what is taken as written. One without a target needs a text.
func head(toks []dokuTok, closing dokuKind, brackets string) (target string, text []dokuTok, n int) {
	target, open := strings.CutSuffix(toks[0].raw[2:], "|")
	if !open {
		return target[:len(target)-2], nil, 1
	}
	for i := 1; i < len(toks); i++ {
		switch t := toks[i]; {
		case t.kind == closing && target == "" && i == 1:
			return target, nil, 0
		case t.kind == closing:
			return target, toks[1:i], i + 1
		case t.end > 0:
			i += t.end
		case t.kind != monoTok && strings.ContainsAny(t.raw, brackets):
			return target, nil, 0
		}
	}
	return target, nil, 0
}

// holdsFile: whether toks, a link's text, has a file in it, outside its
// footnotes.
func holdsFile(toks []dokuTok) bool {
	for i := 0; i < len(toks); i++ {
		if toks[i].kind == mediaTok {
			return true
		}
		i += toks[i].end
	}
	return false
}

// dokuRef: a link or a reference to a file: as the report names it (as
// written, on one line), its target as written, its text.
type dokuRef struct {
	as, target string
	text       []dokuUnit
	hasText    bool // a "|" after the target, whether a text follows or not
}

// ref: the dokuRef of toks, all of one.
func (p *dokuPage) ref(toks []dokuTok, target string, text []dokuUnit) dokuRef {
	var raw strings.Builder
	for _, t := range toks {
		raw.WriteString(t.raw)
	}
	return dokuRef{oneLine(p.written(raw.String())), target, text, strings.HasSuffix(toks[0].raw, "|")}
}

// ---- writing ----

// pairSigns makes each pair of two sign units, with something between, the
// markup open and close: the nearest closing pair, whatever stands between,
// as DokuWiki pairs them.
func pairSigns(units []dokuUnit, sign, open, closing string) {
	i := nextSigns(units, 0, sign)
	for i >= 0 {
		j := nextSigns(units, i+3, sign)
		if j < 0 {
			return
		}
		emphasize(units[i:j+2], open, closing)
		i = nextSigns(units, j+2, sign)
	}
}

// nextSigns: where units from i has two sign units side by side, -1 for
// nowhere.
func nextSigns(units []dokuUnit, i int, sign string) int {
	is := func(u dokuUnit) bool { return u.kind == signUnit && u.md == sign }
	for ; i+1 < len(units); i++ {
		if is(units[i]) && is(units[i+1]) {
			return i
		}
	}
	return -1
}

// emphasize writes open and closing for the two signs units starts and
// ends with, the spaces DokuWiki allows inside them moved outside, where
// markdown wants them. Around blanks alone the signs stay text.
func emphasize(units []dokuUnit, open, closing string) {
	blank := func(u dokuUnit) bool { return u.md == "" || u.kind == textUnit && strings.TrimSpace(u.md) == "" }
	n := len(units)
	a, z := 2, n-2
	for a < z && blank(units[a]) {
		a++
	}
	if a == z {
		return
	}
	for blank(units[z-1]) {
		z--
	}
	lead, trail := takeText(units[2:a]), takeText(units[z:n-2])
	if u := &units[a]; u.kind == textUnit {
		rest := strings.TrimLeftFunc(u.md, unicode.IsSpace)
		lead, u.md = lead+u.md[:len(u.md)-len(rest)], rest
	}
	if u := &units[z-1]; u.kind == textUnit {
		rest := strings.TrimRightFunc(u.md, unicode.IsSpace)
		trail, u.md = u.md[len(rest):]+trail, rest
	}
	units[0], units[1] = dokuUnit{textUnit, lead}, dokuUnit{openUnit, open}
	units[n-2], units[n-1] = dokuUnit{closeUnit, closing}, dokuUnit{textUnit, trail}
}

// takeText: what units hold, all of it text, taken out of them.
func takeText(units []dokuUnit) string {
	var b strings.Builder
	for i := range units {
		b.WriteString(units[i].md)
		units[i].md = ""
	}
	return b.String()
}

// trimUnits: units without the spaces around them.
func trimUnits(units []dokuUnit) []dokuUnit {
	units = slices.Clone(units)
	for len(units) > 0 {
		if u := &units[0]; u.kind == textUnit {
			u.md = strings.TrimLeftFunc(u.md, unicode.IsSpace)
		}
		if units[0].md != "" {
			break
		}
		units = units[1:]
	}
	for len(units) > 0 {
		last := &units[len(units)-1]
		if last.kind == textUnit {
			last.md = strings.TrimRightFunc(last.md, unicode.IsSpace)
		}
		if last.md != "" {
			break
		}
		units = units[:len(units)-1]
	}
	return units
}

// joinUnits: units as markdown, their text escaped for where they stand.
// What markdown would misread side by side is put together first: code beside
// code is one span (their backticks would run together), text beside text is
// escaped as one (an address the renderer links may be in pieces), an
// emphasis that ends where the same one starts goes on.
func joinUnits(units []dokuUnit, c dokuCtx) string {
	kept := make([]dokuUnit, 0, len(units))
	for _, u := range units {
		last := len(kept) - 1
		switch {
		case u.md == "":
		case last >= 0 && kept[last].kind == closeUnit && u.kind == openUnit && kept[last].md == u.md:
			kept = kept[:last]
		default:
			kept = append(kept, u)
		}
	}
	kind := func(i int) dokuUnitKind {
		if kept[i].kind == signUnit { // left without a pair
			return textUnit
		}
		return kept[i].kind
	}
	var b strings.Builder
	for i := 0; i < len(kept); {
		k := kind(i)
		var run strings.Builder
		for ; i < len(kept) && kind(i) == k; i++ {
			run.WriteString(kept[i].md)
		}
		switch k {
		case textUnit:
			b.WriteString(c.escape(run.String()))
		case codeUnit:
			b.WriteString(c.code(run.String(), b.String()))
		default:
			b.WriteString(run.String())
		}
	}
	return b.String()
}
