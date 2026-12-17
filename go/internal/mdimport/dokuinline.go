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
	// htmlTagRE: an HTML-like tag; DokuWiki's own are keptTags, others a
	// plugin's (<wrap>, <WRAP> …) or text.
	htmlTagRE = regexp.MustCompile(`^</?([A-Za-z][\w-]*)[^<>]*>`)
	keptTags  = map[string]bool{"del": true, "sup": true, "sub": true}
	// macroRE: ~~NOTOC~~, ~~NOCACHE~~, a plugin's ~~DISCUSSION~~ …
	macroRE  = regexp.MustCompile(`~~[A-Z]+(?::[^~]*)?~~`)
	entityRE = regexp.MustCompile(`^&(?:#\d+|#[xX][0-9a-fA-F]+|[A-Za-z][A-Za-z0-9]*);`)
	// mdStartRE: a line's start markdown reads as a block: a heading, a
	// list item, a quote, a definition, a setext underline.
	mdStartRE = regexp.MustCompile(`^ {0,3}(?:#{1,6}(?:[ \t]|$)|[-+*:](?:[ \t]|$)|>|\d{1,9}[.)](?:[ \t]|$)|=+[ \t]*$|-+[ \t]*$)`)
)

// inline: a line's text as markdown. Monospace, footnotes, links, media,
// bare URLs and line breaks are converted (or kept) first and held aside,
// so neither the escaping nor the emphasis after them touches them (a
// URL's "//" is never italic); <del>, <sup> and <sub> are HTML Zonewiki
// shows as they are.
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
	p.plugins(s)
	s = escapeText(s)
	s = emphasis(s, boldRE, "**", "**")
	s = emphasis(s, italicRE, "*", "*")
	s = emphasis(s, underlineRE, "<u>", "</u>")
	return unmark(s, heldRE, held)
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
		if g := htmlTagRE.FindStringSubmatch(s[i:]); g != nil && s[i+1] != '/' && !keptTags[g[1]] {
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

// escapeRun: whether markdown would read the run of c at s[i:i+n] where
// DokuWiki shows it as written. "**" and "__" are DokuWiki's own marks;
// a "_" inside a word and a "*" between spaces are text in markdown too.
var escapeRun = map[byte]func(s string, i, n int) bool{
	'\\': func(s string, i, n int) bool { return i+1 < len(s) && isASCIIPunct(s[i+1]) },
	'`':  func(string, int, int) bool { return true },
	'*':  func(s string, i, n int) bool { return n != 2 && !(spaceAt(s, i-1) && spaceAt(s, i+n)) },
	'_':  func(s string, i, n int) bool { return n != 2 && !(wordBefore(s, i) && wordAt(s, i+n)) },
	'~':  func(s string, i, n int) bool { return strings.IndexByte(s[i+n:], '~') >= 0 },
	'$':  func(s string, i, n int) bool { return strings.IndexByte(s[i+n:], '$') >= 0 },
	'[':  func(s string, i, n int) bool { return strings.IndexByte(s[i+n:], ']') >= 0 },
	'<': func(s string, i, n int) bool {
		if g := htmlTagRE.FindStringSubmatch(s[i:]); g != nil {
			return !keptTags[g[1]]
		}
		return strings.HasPrefix(s[i:], "<!--") || strings.HasPrefix(s[i:], "<?")
	},
	'&': func(s string, i, n int) bool { return entityRE.MatchString(s[i:]) },
	'@': func(s string, i, n int) bool {
		return (i == 0 || spaceAt(s, i-1) || strings.IndexByte("([{>,;:", s[i-1]) >= 0) && wordAt(s, i+1)
	},
}

// escapeText: s with what markdown would read in it, and DokuWiki shows
// as written, escaped: as few backslashes as keep it readable.
func escapeText(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		c, n := s[i], 1
		if c != '\\' {
			for i+n < len(s) && s[i+n] == c {
				n++
			}
		}
		if f := escapeRun[c]; f != nil && f(s, i, n) {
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
