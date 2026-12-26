// What dokuread.go writes a DokuWiki line's pieces with (A DokuWiki in
// docs/spec/editor.md): the escapers of its text, bare URLs, footnotes, a
// plugin's syntax.

package mdimport

import (
	"regexp"
	"strconv"
	"strings"

	"zonewiki/internal/mdtext"
)

var (
	// pluginMediaRE: {{page>…}}, {{tag>…}}, {{indexmenu>…}}: a plugin's, by
	// its target.
	pluginMediaRE = regexp.MustCompile(`^\s*[\w-]+>`)
	// htmlTagRE: an HTML-like tag; DokuWiki's own are keptTagLen's, others a
	// plugin's (<wrap>, <WRAP> …) or text.
	htmlTagRE = regexp.MustCompile(`^</?([A-Za-z][\w-]*)[^<>]*>`)
	// unclosed: what DokuWiki takes as written when closed; open, it is
	// text.
	unclosed = map[string]bool{"code": true, "file": true, "nowiki": true, "html": true, "php": true}
	// macroRE: ~~NOTOC~~, ~~NOCACHE~~, a plugin's ~~DISCUSSION~~ …
	macroRE = regexp.MustCompile(`~~[A-Z]+(?::[^~]*)?~~`)
	// mdStartRE: a line's start markdown reads as a block: a heading, a
	// list item, a quote, a definition, a setext underline, a rule, the row
	// under a table's header.
	mdStartRE = regexp.MustCompile(`^ {0,3}(?:#{1,6}(?:[ \t]|$)|[-+*:](?:[ \t]|$)|>|\d{1,9}[.)](?:[ \t]|$)|=+[ \t]*$|:?-[- \t]*:?[ \t]*$)`)
	// noteStartRE: a footnote's mark with a ":" after it at a line's start,
	// which markdown reads as the footnote's text.
	noteStartRE = regexp.MustCompile(`^ {0,3}\[\^\d+\]:`)
	// tagLineRE: a line that is a tag alone, which markdown reads as an
	// HTML block's start, the lines after it raw HTML up to a blank one.
	// Only a tag the converter writes (<del>, <br> …) can stand there: the
	// text's "<" is escaped.
	tagLineRE = regexp.MustCompile(`^ {0,3}</?[A-Za-z][A-Za-z0-9-]*>[ \t]*$`)
)

// linkedSchemes: the schemes of a bare URL the renderer links (its
// urlRE).
var linkedSchemes = map[string]bool{"http": true, "https": true, "ftp": true}

// bareURL: a bare URL (urlTok): a link when the renderer would link it, an
// address without a scheme one that shows it as typed, else its text.
func bareURL(u string) dokuUnit {
	if strings.HasPrefix(u, "www.") {
		return dokuUnit{otherUnit, mdLinkTo("http://"+u, escapeLabel(u))}
	}
	if scheme, _, _ := strings.Cut(u, ":"); linkedSchemes[strings.ToLower(scheme)] {
		return dokuUnit{otherUnit, "<" + u + ">"}
	}
	return dokuUnit{textUnit, u}
}

// bareURLEnd: the bare URL m without the signs that end a sentence after
// it (".", ",", ")" with no "(" in it …), as the renderer links one. The
// parentheses are counted once: a count a turn made it quadratic.
func bareURLEnd(m string) string {
	opened, closed := strings.Count(m, "("), strings.Count(m, ")")
	for {
		u := strings.TrimRight(m, ".,:;!?'*_~")
		if strings.HasSuffix(u, ")") && opened < closed {
			u, closed = u[:len(u)-1], closed-1
		}
		if u == m {
			return u
		}
		m = u
	}
}

// footnote: the footnote whose text is toks, as its mark; the text goes to
// the page's end, on one line, its start escaped as a line's (a footnote
// holds blocks).
func (p *dokuPage) footnote(toks []dokuTok) string {
	p.notes = append(p.notes, "")
	i := len(p.notes)
	p.notes[i-1] = escapeStart(strings.TrimSpace(oneLine(p.running(toks))))
	return "[^" + strconv.Itoa(i) + "]"
}

// media: a reference to a file in running text; a plugin's {{page>…}} is
// kept as text, reported.
func (p *dokuPage) media(m dokuRef) []dokuUnit {
	if pluginMediaRE.MatchString(m.target) {
		p.lost(code("{{"+m.target[:strings.IndexByte(m.target, '>')+1]+"…}}"), "a plugin's syntax, is kept as text")
		return m.fileText()
	}
	return p.d.media(p.n, m, false)
}

// fileText: a reference to a file as text, as it is written.
func (m dokuRef) fileText() []dokuUnit {
	units := []dokuUnit{{textUnit, "{{" + m.target}}
	if m.hasText {
		units = append(append(units, dokuUnit{textUnit, "|"}), m.text...)
	}
	return append(units, dokuUnit{textUnit, "}}"})
}

// plugins reports the tags and macros of s that aren't DokuWiki's own:
// a plugin's syntax, kept as text.
func (p *dokuPage) plugins(s string) {
	for i := strings.IndexByte(s, '<'); i >= 0; i = nextByte(s, i, '<') {
		tag := s[i:]
		if j := nextByte(s, i, '<'); j >= 0 {
			tag = s[i:j] // a tag holds none: no search goes over the rest
		}
		g := htmlTagRE.FindStringSubmatch(tag)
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

// mdSigns: every sign markdown or a Zonewiki extension reads in running
// text (HTML, entities, links, wikilinks and embeds, footnotes, code,
// emphasis, strikethrough, math, mentions, headings), each escaped with a
// backslash wherever it stands; a "|" is written "&#124;" (a table splits
// a row at it even escaped, and an image's caption reads "\|300" as a
// width). labelSigns: those a wikilink's label reads, its HTML escaped by
// the renderer and "[", "]" and "|" taken out of it (renderLabel,
// mdtext.PageWikilink).
const (
	mdSigns    = "\\`*_[]<>$@~&!#"
	labelSigns = "\\`*_$@~!#"
)

// escapeText: s, a piece of a DokuWiki's text on one line (a line's, a
// link's or an image's), with every one of mdSigns escaped, whatever stands
// around it: no HTML, link, code, emphasis, math, mention
// or wikilink comes of it, alone or beside anything the converter writes.
// Nor does the renderer make a link of an address in it (startsLink): it
// would take the converter's markup after it for the address's end. The one
// escaper of DokuWiki text; the markup the converter writes never goes
// through it.
func escapeText(s string) string {
	return strings.ReplaceAll(escapeSigns(s, mdSigns, true), "|", "&#124;")
}

// escapeLabel: escapeText of the text of a markdown link or an image, in
// which the renderer links no address, and of a heading, whose line is the
// page's title as it stands. There it links one, but takes nothing after it
// along: a heading holds text alone, each sign in it behind a "\", at which
// such a link ends.
func escapeLabel(s string) string {
	return strings.ReplaceAll(escapeSigns(s, mdSigns, false), "|", "&#124;")
}

// wikiLabel: s, DokuWiki's text, as a wikilink's label: what would break
// the wikilink taken out, the rest of labelSigns escaped.
func wikiLabel(s string) string {
	return escapeSigns(mdtext.WikilinkBreakers.ReplaceAllString(s, ""), labelSigns, true)
}

func escapeSigns(s, signs string, links bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if strings.IndexByte(signs, s[i]) >= 0 || links && startsLink(s, i) {
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// startsLink: whether at i is the sign of an address in s without which the
// renderer makes no link of it: the ":" of "http://", "https://" or "ftp://",
// the "." of "www." (goldmark's linkify, with render's urlRE; a mail address
// has its "@" escaped). It links none after a letter, a digit or a "/".
func startsLink(s string, i int) bool {
	start := i
	switch before := s[:i]; {
	case s[i] == '.' && strings.HasSuffix(before, "www") && len(s) > i+1 && s[i+1] > ' ':
		start -= len("www")
	case !strings.HasPrefix(s[i:], "://") || len(s) == i+3 || s[i+3] <= ' ': // no host
		return false
	case strings.HasSuffix(before, "http"):
		start -= len("http")
	case strings.HasSuffix(before, "https"):
		start -= len("https")
	case strings.HasSuffix(before, "ftp"):
		start -= len("ftp")
	default:
		return false
	}
	return start == 0 || !isWord(s[start-1]) && s[start-1] != '/'
}

// startsMail: whether md ends in what the renderer may take for the start of a
// mail address. It takes a "`" and a "*" into one, so in "a`@x.org<b>`" the
// address would end in the code, and the "<b>" after it be a tag.
func startsMail(md string) bool {
	for i := len(md) - 1; i >= 0; i-- {
		if c := md[i]; isWord(c) {
			return true
		} else if strings.IndexByte("!#$%&'*+-./=?^`{|}~", c) < 0 {
			return false
		}
	}
	return false
}

// escapeStart: text, the finished text of a line (its lines, when it holds
// text as written of several), each start escaped that markdown would read
// as a block's (a list item, a definition, a setext underline …); "#", ">"
// and "*" escapeText escapes anywhere. The blanks a line starts with go, but
// for one: more would put it in the list item above, whatever its depth, or
// make it code. It runs last, so nothing put in later moves a line's start or
// end.
func escapeStart(text string) string {
	var b strings.Builder
	for _, l := range mdtext.SplitLines(text) {
		body := mdtext.LineBody(l)
		b.WriteString(escapeLineStart(body) + l[len(body):])
	}
	return b.String()
}

// escapeLineStart: escapeStart of a line. A tag alone gets a space after it
// written "&#32;", so it is no HTML block's start but the tag it is.
func escapeLineStart(line string) string {
	if text := strings.TrimLeft(line, " \t"); len(line)-len(text) > 1 || strings.HasPrefix(line, "\t") {
		line = text
	}
	if tagLineRE.MatchString(line) {
		return strings.TrimRight(line, " \t") + "&#32;"
	}
	if m := noteStartRE.FindString(line); m != "" {
		return m[:len(m)-1] + `\` + line[len(m)-1:]
	}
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
