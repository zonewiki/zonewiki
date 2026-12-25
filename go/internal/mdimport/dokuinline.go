// A DokuWiki line's text as markdown (A DokuWiki in docs/spec/editor.md):
// monospace, footnotes, links, media and bare URLs converted and held
// aside, then what markdown would read in the rest but DokuWiki shows as
// written escaped, then bold, italic and underline.

package mdimport

import (
	"regexp"
	"strconv"
	"strings"

	"zonewiki/internal/mdtext"
)

var (
	monoRE      = regexp.MustCompile(`''(.+?)''`)
	footnoteRE  = regexp.MustCompile(`\(\((.+?)\)\)`)
	dokuLinkRE  = regexp.MustCompile(`\[\[[^\[\]\n]+\]\]`)
	dokuMediaRE = regexp.MustCompile(`\{\{[^{}\n]+\}\}`)
	// bareURLRE ends at a mark of what is held aside: a "\" of the URL,
	// written as it is, would undo the escape that text starts with.
	bareURLRE   = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s<>"\[\]{}\x{E000}\x{E002}]+`)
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
	macroRE = regexp.MustCompile(`~~[A-Z]+(?::[^~]*)?~~`)
	// mdStartRE: a line's start markdown reads as a block: a heading, a
	// list item, a quote, a definition, a setext underline.
	mdStartRE = regexp.MustCompile(`^ {0,3}(?:#{1,6}(?:[ \t]|$)|[-+*:](?:[ \t]|$)|>|\d{1,9}[.)](?:[ \t]|$)|=+[ \t]*$|-+[ \t]*$)`)
	// tagLineRE: a line that is a tag alone, which markdown reads as an
	// HTML block's start, the lines after it raw HTML up to a blank one.
	// Only a tag the converter writes (<del>, <br> …) can stand there: the
	// text's "<" is escaped.
	tagLineRE = regexp.MustCompile(`^ {0,3}</?[A-Za-z][A-Za-z0-9-]*>[ \t]*$`)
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
	notes := map[string]bool{}
	// afterLink: a link's or a file's markup, its footnotes after it, not in
	// its text (where "[^1]" would stand by the link's own "[").
	afterLink := func(m string, markup func(string) string) string {
		moved := ""
		m = heldRE.ReplaceAllStringFunc(m, func(k string) string {
			if notes[k] {
				moved += k
				return ""
			}
			return k
		})
		return hold(markup(m)) + moved
	}
	s = monoRE.ReplaceAllStringFunc(s, func(m string) string { return hold(code(m[2 : len(m)-2])) })
	s = footnoteRE.ReplaceAllStringFunc(s, func(m string) string {
		k := hold(p.footnote(m[2 : len(m)-2]))
		notes[k] = true
		return k
	})
	s = dokuLinkRE.ReplaceAllStringFunc(s, func(m string) string {
		return afterLink(m, func(m string) string { return p.d.link(p.n, m) })
	})
	s = dokuMediaRE.ReplaceAllStringFunc(s, func(m string) string { return afterLink(m, p.media) })
	s = bareURLRE.ReplaceAllStringFunc(s, func(m string) string {
		u := bareURLEnd(m)
		return hold(bareURL(u)) + m[len(u):]
	})
	s = lineBreakRE.ReplaceAllStringFunc(s, func(string) string { return hold("<br>") })
	s = keptTagRE.ReplaceAllStringFunc(s, hold)
	p.plugins(s)
	bold, italic := hold("**"), hold("*")
	s = emphasis(s, boldRE, bold, bold)
	s = emphasis(s, italicRE, italic, italic)
	s = emphasis(s, underlineRE, hold("<u>"), hold("</u>"))
	return unmark(escapeText(s), heldRE, held)
}

// linkedSchemes: the schemes of a bare URL the renderer links (its
// urlRE).
var linkedSchemes = map[string]bool{"http": true, "https": true, "ftp": true}

// bareURL: a bare URL as markdown: an autolink when the renderer would
// link it, else its text; either way nothing in it pairs with the text
// around it.
func bareURL(u string) string {
	if scheme, _, _ := strings.Cut(u, ":"); linkedSchemes[strings.ToLower(scheme)] {
		return "<" + u + ">"
	}
	return escapeText(u)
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

// footnote: ((text)) as a markdown footnote's mark; its text goes to the
// page's end, its start escaped as a line's (a footnote holds blocks).
func (p *dokuPage) footnote(text string) string {
	p.notes = append(p.notes, "")
	i := len(p.notes)
	p.notes[i-1] = escapeStart(p.inline(strings.TrimSpace(text)))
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
// heading's, a link's or an image's), with every one of mdSigns escaped,
// whatever stands around it: no HTML, link, code, emphasis, math, mention
// or wikilink comes of it, alone or beside anything the converter writes.
// The one escaper of DokuWiki text; the markup the converter writes never
// goes through it.
func escapeText(s string) string {
	return strings.ReplaceAll(escapeSigns(s, mdSigns), "|", "&#124;")
}

// wikiLabel: s, DokuWiki's text, as a wikilink's label: what would break
// the wikilink taken out, the rest of labelSigns escaped.
func wikiLabel(s string) string {
	return escapeSigns(mdtext.WikilinkBreakers.ReplaceAllString(s, ""), labelSigns)
}

func escapeSigns(s, signs string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if strings.IndexByte(signs, s[i]) >= 0 {
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// literal: s, DokuWiki's text as written (<nowiki>, %%), escaped line by
// line, each line's start too.
func literal(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = escapeStart(escapeText(l))
	}
	return strings.Join(lines, "\n")
}

// escapeStart: line with a start markdown would read as a block (a
// list item, a definition, a setext underline …) escaped; "#", ">" and
// "*" escapeText escapes anywhere. A tag alone gets a space after it
// written "&#32;", so it is no HTML block's start but the tag it is.
func escapeStart(line string) string {
	if tagLineRE.MatchString(line) {
		return strings.TrimRight(line, " \t") + "&#32;"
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
