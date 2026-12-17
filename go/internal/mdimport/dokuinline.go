// A DokuWiki line's text as markdown (A DokuWiki in docs/spec/editor.md):
// monospace, footnotes, links, media and bare URLs converted and held
// aside, then what markdown would read in the rest but DokuWiki shows as
// written escaped, then bold, italic and underline.

package mdimport

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	monoRE      = regexp.MustCompile(`''(.+?)''`)
	footnoteRE  = regexp.MustCompile(`\(\((.+?)\)\)`)
	dokuLinkRE  = regexp.MustCompile(`\[\[[^\[\]\n]+\]\]`)
	dokuMediaRE = regexp.MustCompile(`\{\{[^{}\n]+\}\}`)
	bareURLRE   = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s<>"\[\]{}]+`)
	boldRE      = regexp.MustCompile(`\*\*(.+?)\*\*`)
	italicRE    = regexp.MustCompile(`//(.+?)//`)
	underlineRE = regexp.MustCompile(`__(.+?)__`)
	lineBreakRE = regexp.MustCompile(`\\\\(?:[ \t]+|$)`)
	// pluginMediaRE: {{page>…}}, {{tag>…}}, {{indexmenu>…}}: a plugin's.
	pluginMediaRE = regexp.MustCompile(`^\{\{\s*[\w-]+>`)
	// htmlTagRE: an HTML-like tag; DokuWiki's own are keptTagRE, others a
	// plugin's (<wrap>, <WRAP> …) or text.
	htmlTagRE = regexp.MustCompile(`^</?([A-Za-z][\w-]*)[^<>]*>`)
	// keptTagRE: DokuWiki's own tags, bare: the HTML the converter writes
	// for them (one with attributes is text).
	keptTagRE = regexp.MustCompile(`</?(?:del|sup|sub)>`)
	// unclosed: what DokuWiki takes as written when closed; open, it is
	// text.
	unclosed = map[string]bool{"code": true, "file": true, "nowiki": true, "html": true, "php": true}
	// macroRE: ~~NOTOC~~, ~~NOCACHE~~, a plugin's ~~DISCUSSION~~ …
	macroRE  = regexp.MustCompile(`~~[A-Z]+(?::[^~]*)?~~`)
	entityRE = regexp.MustCompile(`^&(?:#\d+|#[xX][0-9a-fA-F]+|[A-Za-z][A-Za-z0-9]*);`)
	// mdStartRE: a line's start markdown reads as a block: a heading, a
	// list item, a quote, a definition, a setext underline.
	mdStartRE = regexp.MustCompile(`^ {0,3}(?:#{1,6}(?:[ \t]|$)|[-+*:](?:[ \t]|$)|>|\d{1,9}[.)](?:[ \t]|$)|=+[ \t]*$|-+[ \t]*$)`)
)

// inline: a line's text as markdown. What it converts (monospace,
// footnotes, links, media, bare URLs, line breaks, DokuWiki's own <del>,
// <sup> and <sub>, bold, italic, underline) is held aside as the markup
// the converter writes; the text left, and only it, goes through
// escapeText.
func (p *dokuPage) inline(s string) string {
	var held []string
	hold := func(t string) string {
		held = append(held, t)
		return "\uE002" + strconv.Itoa(len(held)-1) + "\uE003"
	}
	s = monoRE.ReplaceAllStringFunc(s, func(m string) string { return hold(code(m[2 : len(m)-2])) })
	s = footnoteRE.ReplaceAllStringFunc(s, func(m string) string { return hold(p.footnote(m[2 : len(m)-2])) })
	s = dokuLinkRE.ReplaceAllStringFunc(s, func(m string) string { return hold(p.d.link(p.n, m)) })
	s = dokuMediaRE.ReplaceAllStringFunc(s, func(m string) string { return hold(p.media(m)) })
	s = bareURLRE.ReplaceAllStringFunc(s, hold)
	s = lineBreakRE.ReplaceAllStringFunc(s, func(string) string { return hold("<br>") })
	s = keptTagRE.ReplaceAllStringFunc(s, hold)
	p.plugins(s)
	bold, italic := hold("**"), hold("*")
	s = emphasis(s, boldRE, bold, bold)
	s = emphasis(s, italicRE, italic, italic)
	s = emphasis(s, underlineRE, hold("<u>"), hold("</u>"))
	return unmark(escapeText(s), heldRE, held)
}

// footnote: ((text)) as a markdown footnote's mark; its text goes to the
// page's end.
func (p *dokuPage) footnote(text string) string {
	p.notes = append(p.notes, "")
	i := len(p.notes)
	p.notes[i-1] = p.inline(strings.TrimSpace(text))
	return "[^" + strconv.Itoa(i) + "]"
}

// media: {{…}} as an image or a link to the file; a plugin's {{page>…}}
// is kept as text, reported.
func (p *dokuPage) media(m string) string {
	if pluginMediaRE.MatchString(m) {
		p.lost(code(m[:strings.IndexByte(m, '>')+1]+"…}}"), "a plugin's syntax, is kept as text")
		return literal(m)
	}
	return p.d.media(p.n, m)
}

// plugins reports the tags and macros of s that aren't DokuWiki's own:
// a plugin's syntax, kept as text.
func (p *dokuPage) plugins(s string) {
	for i := strings.IndexByte(s, '<'); i >= 0; i = nextByte(s, i, '<') {
		g := htmlTagRE.FindStringSubmatch(s[i:])
		switch {
		case g == nil || s[i+1] == '/':
		case unclosed[strings.ToLower(g[1])]:
			p.lost(code("<"+g[1]+">"), "never closed, is kept as text")
		default:
			p.lost(code("<"+g[1]+">"), "a plugin's syntax, is kept as text")
		}
	}
	for _, m := range macroRE.FindAllString(s, -1) {
		p.lost(code(m), "a plugin's or DokuWiki's instruction, is kept as text")
	}
}

func nextByte(s string, i int, c byte) int {
	if j := strings.IndexByte(s[i+1:], c); j >= 0 {
		return i + 1 + j
	}
	return -1
}

// textScan: a text being escaped, and where its last "]", "$" and "~"
// are (-1 for none), so a rule asks "another after it?" in one step.
type textScan struct {
	s                     string
	close, dollar, tildes int
}

// escapeRun: whether markdown or Zonewiki would read the run of c at
// s[i:i+n] where DokuWiki shows it as written. A "_" inside a word and a
// "*" between spaces are text in markdown too; a lone "$" or "~" opens
// nothing.
var escapeRun = map[byte]func(e *textScan, i, n int) bool{
	'\\': func(e *textScan, i, n int) bool { return i+1 < len(e.s) && isASCIIPunct(e.s[i+1]) },
	'`':  func(*textScan, int, int) bool { return true },
	']':  func(*textScan, int, int) bool { return true },
	'*':  func(e *textScan, i, n int) bool { return !(spaceAt(e.s, i-1) && spaceAt(e.s, i+n)) },
	'_':  func(e *textScan, i, n int) bool { return !(wordBefore(e.s, i) && wordAt(e.s, i+n)) },
	'~':  func(e *textScan, i, n int) bool { return n > 1 || e.tildes >= i+n },
	'$':  func(e *textScan, i, n int) bool { return n > 1 || e.dollar >= i+n },
	'[':  func(e *textScan, i, n int) bool { return e.close > i },
	'|':  func(e *textScan, i, n int) bool { return i+n < len(e.s) && e.s[i+n] >= '0' && e.s[i+n] <= '9' },
	'<': func(e *textScan, i, n int) bool {
		return i+1 < len(e.s) && (e.s[i+1]|0x20 >= 'a' && e.s[i+1]|0x20 <= 'z' || strings.IndexByte("/!?", e.s[i+1]) >= 0)
	},
	'&': func(e *textScan, i, n int) bool { return entityRE.MatchString(e.s[i:]) },
	'@': func(e *textScan, i, n int) bool {
		return (i == 0 || spaceAt(e.s, i-1) || strings.IndexByte("([{>,;:", e.s[i-1]) >= 0) && wordAt(e.s, i+1)
	},
}

// escapeText: s, a piece of a DokuWiki's text (a line's, a heading's, a
// link's or an image's), with every sign markdown or Zonewiki would read
// in it escaped (escapeRun): no HTML, link, code, emphasis, math, mention
// or wikilink comes of it; as few backslashes as keep it readable. The
// one escaper of DokuWiki text; the markup the converter writes never
// goes through it.
func escapeText(s string) string {
	e := &textScan{s: s, close: strings.LastIndexByte(s, ']'), dollar: strings.LastIndexByte(s, '$'), tildes: strings.LastIndexByte(s, '~')}
	var b strings.Builder
	for i := 0; i < len(s); {
		c, n := s[i], 1
		if c != '\\' {
			for i+n < len(s) && s[i+n] == c {
				n++
			}
		}
		if f := escapeRun[c]; f != nil && f(e, i, n) {
			b.WriteString(strings.Repeat(`\`+string(c), n))
		} else {
			b.WriteString(s[i : i+n])
		}
		i += n
	}
	return b.String()
}

// literal: s, DokuWiki's text as written (<nowiki>, %%), with every sign
// markdown would read escaped, each line's start too.
func literal(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c < utf8.RuneSelf && strings.ContainsRune("\\`*_~$[]<>&@|", c) {
			b.WriteByte('\\')
		}
		b.WriteRune(c)
	}
	lines := strings.Split(b.String(), "\n")
	for i, l := range lines {
		lines[i] = escapeStart(l)
	}
	return strings.Join(lines, "\n")
}

// escapeStart: line with a start markdown would read as a block (a
// heading, a list item, a quote …) escaped.
func escapeStart(line string) string {
	m := mdStartRE.FindString(line)
	if m == "" {
		return line
	}
	k := len(m) - len(strings.TrimLeft(m, " "))
	for k < len(line) && line[k] >= '0' && line[k] <= '9' {
		k++
	}
	return line[:k] + `\` + line[k:]
}

func isASCIIPunct(c byte) bool {
	return c < utf8.RuneSelf && unicode.IsPunct(rune(c)) || strings.IndexByte("$+<=>^`|~", c) >= 0
}

// spaceAt: whether s has a space at i, or i is outside it.
func spaceAt(s string, i int) bool {
	return i < 0 || i >= len(s) || s[i] == ' ' || s[i] == '\t'
}

// wordAt: whether s has a letter or a digit at i.
func wordAt(s string, i int) bool {
	r, _ := utf8.DecodeRuneInString(s[min(i, len(s)):])
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// wordBefore: whether s has a letter or a digit just before i.
func wordBefore(s string, i int) bool {
	r, _ := utf8.DecodeLastRuneInString(s[:i])
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// emphasis: each match of re in s between open and close, the spaces
// DokuWiki allows inside its marks moved outside, where markdown wants
// them.
func emphasis(s string, re *regexp.Regexp, open, close string) string {
	return re.ReplaceAllStringFunc(s, func(m string) string {
		inner := re.FindStringSubmatch(m)[1]
		core := strings.TrimSpace(inner)
		if core == "" {
			return m
		}
		lead := inner[:strings.Index(inner, core)]
		return lead + open + core + close + inner[len(lead)+len(core):]
	})
}
