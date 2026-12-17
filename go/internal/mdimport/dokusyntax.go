// A DokuWiki page's text as markdown (A DokuWiki in docs/spec/editor.md):
// a pass over its lines, block by block, each line's text through an
// inline pass. What DokuWiki takes as written (<code>, <file>, <nowiki>,
// %%…%%) is masked first, so neither pass touches it.

package mdimport

import (
	"regexp"
	"strconv"
	"strings"

	"zonewiki/internal/mdtext"
)

var (
	// verbatimRE: what DokuWiki shows as written, on one line or several.
	verbatimRE = regexp.MustCompile(`(?s)<code\b[^>]*>.*?</code>|<file\b[^>]*>.*?</file>|<nowiki>.*?</nowiki>|%%.*?%%`)
	// dokuHeadingRE: "====== Title ======" (2 the title); six "=" are a
	// level 1 heading, two a level 5.
	dokuHeadingRE = regexp.MustCompile(`^[ \t]*(={2,})[ \t]*(.*?)[ \t]*={2,}[ \t]*$`)
	maskedRE      = regexp.MustCompile("\uE000(\\d+)\uE001")
	heldRE        = regexp.MustCompile("\uE002(\\d+)\uE003")
)

// maskVerbatim: text with what DokuWiki takes as written held aside, a
// mark in its place, and what was held.
func maskVerbatim(text string) (string, []string) {
	var held []string
	return verbatimRE.ReplaceAllStringFunc(text, func(m string) string {
		held = append(held, m)
		return "\uE000" + strconv.Itoa(len(held)-1) + "\uE001"
	}), held
}

// unmark: text with each mark of re put back to what it held, those
// held in what was held too.
func unmark(text string, re *regexp.Regexp, held []string) string {
	for re.MatchString(text) {
		text = re.ReplaceAllStringFunc(text, func(m string) string {
			i, _ := strconv.Atoi(re.FindStringSubmatch(m)[1])
			return held[i]
		})
	}
	return text
}

// firstDokuHeading: the text of a page's first heading as written, ""
// for none.
func firstDokuHeading(raw string) string {
	masked, held := maskVerbatim(raw)
	for _, line := range mdtext.SplitLines(masked) {
		if g := dokuHeadingRE.FindStringSubmatch(mdtext.LineBody(line)); g != nil && g[2] != "" {
			return unmark(g[2], maskedRE, held)
		}
	}
	return ""
}

var mdSubheadingRE = regexp.MustCompile(`^#{2,6} (.*)$`)

// titled: text (held's marks in it) with a level 1 heading, the page's
// title: its first line made one when it is the heading the title comes
// from, else "# title" on top.
func titled(text, title string, held []string) string {
	lines := mdtext.SplitLines(text)
	for i, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		if g := mdSubheadingRE.FindStringSubmatch(mdtext.LineBody(l)); g != nil && unmark(g[1], maskedRE, held) == title {
			lines[i] = "# " + strings.TrimLeft(l, "#")[1:]
			return strings.Join(lines, "")
		}
		break
	}
	return withTitle(text, title)
}

// text: n's text as its page holds it. A page without a level 1 heading
// gets its title as one (titled).
func (d *dokuwiki) text(n *note) string {
	masked, held := maskVerbatim(n.raw)
	lines := mdtext.SplitLines(masked)
	var out strings.Builder
	for i := 0; i < len(lines); {
		i = d.block(n, lines, i, &out)
	}
	text := out.String()
	if !hasH1(text) {
		text = titled(text, n.title, held)
	}
	return unmark(text, maskedRE, held)
}

// block writes the block that starts at lines[i] to out and returns the
// index of the line after it: a heading, else a line of text. (Lists,
// tables, quotes and the rest of DokuWiki's blocks are to come here.)
func (d *dokuwiki) block(n *note, lines []string, i int, out *strings.Builder) int {
	body := mdtext.LineBody(lines[i])
	eol := lines[i][len(body):]
	if g := dokuHeadingRE.FindStringSubmatch(body); g != nil && g[2] != "" {
		level := max(1, 7-min(len(g[1]), 6))
		out.WriteString(strings.Repeat("#", level) + " " + g[2] + eol)
		return i + 1
	}
	out.WriteString(d.inline(n, body) + eol)
	return i + 1
}

var (
	monoRE      = regexp.MustCompile(`''(.+?)''`)
	dokuLinkRE  = regexp.MustCompile(`\[\[[^\[\]\n]+\]\]`)
	dokuMediaRE = regexp.MustCompile(`\{\{[^{}\n]+\}\}`)
	bareURLRE   = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s<>"\[\]{}]+`)
	boldRE      = regexp.MustCompile(`\*\*(.+?)\*\*`)
	italicRE    = regexp.MustCompile(`//(.+?)//`)
	underlineRE = regexp.MustCompile(`__(.+?)__`)
	lineBreakRE = regexp.MustCompile(`\\\\(?:[ \t]+|$)`)
)

// inline: a line's text as markdown. Monospace, links, media and bare
// URLs are converted (or kept) first and held aside, so the emphasis
// after them never reads a URL's "//"; <del>, <sup> and <sub> are HTML
// Zonewiki shows as they are.
func (d *dokuwiki) inline(n *note, s string) string {
	var held []string
	hold := func(t string) string {
		held = append(held, t)
		return "\uE002" + strconv.Itoa(len(held)-1) + "\uE003"
	}
	s = monoRE.ReplaceAllStringFunc(s, func(m string) string { return hold(code(m[2 : len(m)-2])) })
	s = dokuLinkRE.ReplaceAllStringFunc(s, func(m string) string { return hold(d.link(n, m)) })
	s = dokuMediaRE.ReplaceAllStringFunc(s, func(m string) string { return hold(d.media(n, m)) })
	s = bareURLRE.ReplaceAllStringFunc(s, hold)
	s = emphasis(s, boldRE, "**", "**")
	s = emphasis(s, italicRE, "*", "*")
	s = emphasis(s, underlineRE, "<u>", "</u>")
	s = lineBreakRE.ReplaceAllString(s, "<br>")
	return unmark(s, heldRE, held)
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
