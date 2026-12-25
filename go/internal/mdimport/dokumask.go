// What a DokuWiki page holds as written (A DokuWiki in docs/spec/editor.md):
// <code>, <file>, <nowiki>, %%…%%, <html> and <php>, closed. mask holds it
// aside before anything else is read, a mark in its place; the page, its
// title and its anchors are all read from the same masked text. It goes over
// the page once, with the lexer of dokuread.go, so both agree on what is a
// link's or a file's target or a URL, in which "%%" is a sign like any other.

package mdimport

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"zonewiki/internal/mdtext"
)

// markOpen, markClose: around the number of what mask holds aside, in its
// place. dokuSource takes both signs out of a page, so each is mask's.
const (
	markOpen  = "\uE000"
	markClose = "\uE001"
)

var (
	maskedRE    = regexp.MustCompile(markOpen + `(\d+)` + markClose)
	blockMarkRE = regexp.MustCompile("^" + markOpen + `(\d+)` + markClose + "$")
)

// mask: raw with what DokuWiki takes as written held aside, a mark in its
// place, and what was held. A block of code (isBlock) has its mark alone on
// its line, as DokuWiki shows it apart from the text around it.
func mask(raw string) (string, []string) {
	m := &dokuMask{dokuLexer: dokuLexer{page: true, open: -1, lastClose: -1}, raw: raw, blank: true, found: map[string]int{}}
	for m.i < len(raw) {
		if m.i >= len(m.s) {
			m.line()
		}
		if end := m.verbatimEnd(); end > 0 {
			m.hold(raw[m.i:end])
		} else {
			m.step()
		}
	}
	m.out.WriteString(raw[m.copied:])
	return m.out.String(), m.held
}

// dokuMask: the state of mask: the lexer of the line it is in (s is raw up
// to the line's end, so i counts in raw; footnotes don't matter here and are
// text to it), what it wrote and held.
type dokuMask struct {
	dokuLexer
	raw     string
	monoEnd int // where the monospace i is in ends, 0 outside
	held    []string
	out     strings.Builder
	copied  int            // how much of raw is in out
	blank   bool           // the page starts there, or a block of code ended
	found   map[string]int // where closing next saw a sign, len(raw) for nowhere
}

// line goes on to the line i is in: a new one, or, when what was held ended
// in it, the rest of the line that was held in.
func (m *dokuMask) line() {
	if m.i == len(m.s) {
		m.monoEnd = 0
	}
	end := len(m.raw)
	if n := strings.IndexFunc(m.raw[m.i:], mdtext.LineBreak); n >= 0 {
		end = m.i + n + 1 // of a break of more bytes the rest is the next line's
	}
	m.s = m.raw[:end]
}

// step goes over the token at i or, where none starts, to the next sign that
// matters here.
func (m *dokuMask) step() {
	l, closed := m.lexer()
	if closed {
		m.pass(m.i + 2)
		m.monoEnd = 0
		return
	}
	kind, n := l.at(m.s[m.i])
	// No URL starts with "%%": the "//" of "//Note://%%…%%" is italic's.
	if n == 0 || kind == urlTok && strings.HasPrefix(m.raw[m.i:], "://%%") {
		m.i++
		if n := strings.IndexAny(m.s[m.i:], "%<'[{:w"); n >= 0 {
			m.i += n
		} else {
			m.i = len(m.s)
		}
		return
	}
	if kind == monoTok { // gone into: "%%" in it is taken as written
		m.monoEnd, n = m.i+n-2, 2
	}
	m.pass(l.i + n)
}

// lexer: the lexer of what is around i, the line or the monospace in it;
// closed when that ends at i.
func (m *dokuMask) lexer() (l dokuLexer, closed bool) {
	if m.monoEnd > 0 && m.i > m.monoEnd { // its end was in what was held
		m.monoEnd = 0
		if n := strings.Index(m.s[m.i:], "''"); n >= 0 {
			m.monoEnd = m.i + n
		}
	}
	l = m.dokuLexer
	if m.monoEnd > 0 {
		l.s = m.s[:m.monoEnd]
	}
	return l, m.monoEnd > 0 && m.i == m.monoEnd
}

// pass goes on at i, after a token.
func (m *dokuMask) pass(i int) { m.i, m.start = i, i }

// verbatimEnd: where what DokuWiki takes as written that starts at i ends,
// 0 for none: it is closed, on this line or a later one.
func (m *dokuMask) verbatimEnd() int {
	s := m.raw[m.i:]
	if strings.HasPrefix(s, "%%") {
		return m.closing("%%", m.i+2)
	}
	if s[0] != '<' {
		return 0
	}
	for _, t := range [...]struct{ open, end string }{
		{"<nowiki>", "</nowiki>"}, {"<html>", "</html>"}, {"<HTML>", "</HTML>"}, {"<php>", "</php>"}, {"<PHP>", "</PHP>"},
	} {
		if strings.HasPrefix(s, t.open) {
			return m.closing(t.end, m.i+len(t.open))
		}
	}
	// These two with attributes: anything after the name but more of a word.
	for _, t := range [...]struct{ open, end string }{{"<code", "</code>"}, {"<file", "</file>"}} {
		if rest, ok := strings.CutPrefix(s, t.open); ok && rest != "" && !isWord(rest[0]) {
			if text := m.closing(">", m.i+len(t.open)); text > 0 {
				return m.closing(t.end, text)
			}
		}
	}
	return 0
}

func isWord(c byte) bool { return isLetter(c) || '0' <= c && c <= '9' || c == '_' }

// closing: where the first sign at from or after it ends, 0 for none. It
// is asked for each sign with a from that only grows, so where it saw one
// last still holds up to there: no part of the page is searched twice.
func (m *dokuMask) closing(sign string, from int) int {
	at, known := m.found[sign]
	if !known || at < from {
		at = len(m.raw)
		if n := strings.Index(m.raw[from:], sign); n >= 0 {
			at = from + n
		}
		m.found[sign] = at
	}
	if at == len(m.raw) {
		return 0
	}
	return at + len(sign)
}

// hold holds held, which stands at i, aside.
func (m *dokuMask) hold(held string) {
	before, block := m.raw[m.copied:m.i], isBlock(held)
	if block {
		before = strings.TrimRight(before, " \t")
		last, _ := utf8.DecodeLastRuneInString(before)
		if before == "" && !m.blank || before != "" && !mdtext.LineBreak(last) {
			before += "\n"
		}
	}
	m.out.WriteString(before + markOpen + strconv.Itoa(len(m.held)) + markClose)
	m.held = append(m.held, held)
	m.pass(m.i + len(held))
	if block {
		m.monoEnd = 0
		after := strings.TrimLeft(m.raw[m.i:], " \t")
		m.pass(len(m.raw) - len(after))
		if after != "" && after[0] != '\n' && after[0] != '\r' {
			m.out.WriteString("\n")
		}
	}
	m.copied, m.blank = m.i, block
}

// unmark: text with each mark in it replaced by what as makes of the text
// it holds. That is DokuWiki's own, with no mark in it (dokuSource).
func unmark(text string, held []string, as func(held string) string) string {
	return maskedRE.ReplaceAllStringFunc(text, func(m string) string {
		i, _ := strconv.Atoi(m[len(markOpen) : len(m)-len(markClose)])
		return as(held[i])
	})
}

func asWritten(held string) string { return held }

// written: s as the page has it.
func (p *dokuPage) written(s string) string { return unmark(s, p.held, asWritten) }

// shown: s as DokuWiki shows it: what it holds as written without its
// delimiters.
func (p *dokuPage) shown(s string) string { return unmark(s, p.held, heldText) }

// heldText: the text in held, without its delimiters.
func heldText(held string) string {
	if strings.HasPrefix(held, "%%") {
		return held[2 : len(held)-2]
	}
	return held[strings.IndexByte(held, '>')+1 : strings.LastIndex(held, "</")]
}

// isBlock: whether held, what DokuWiki takes as written, is a block of code
// (<code>, <file>, <html>, <php>), not text in a line.
func isBlock(held string) bool {
	return !strings.HasPrefix(held, "%%") && !strings.HasPrefix(held, "<nowiki>")
}
