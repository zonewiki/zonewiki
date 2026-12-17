// A DokuWiki page's text as markdown (A DokuWiki in docs/spec/editor.md):
// what DokuWiki takes as written (<code>, <file>, <nowiki>, %%…%%, <html>,
// <php>) is held aside first, then a pass over the lines block by block
// (headings, lists, preformatted text, quotes, rules, tables in
// dokutable.go, notes), each line's text through the inline pass in
// dokuinline.go.

package mdimport

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"zonewiki/internal/mdtext"
)

var (
	// verbatimRE: what DokuWiki shows as written, on one line or several.
	verbatimRE = regexp.MustCompile(`(?s)<code\b[^>]*>.*?</code>|<file\b[^>]*>.*?</file>|<nowiki>.*?</nowiki>|%%.*?%%|<html>.*?</html>|<HTML>.*?</HTML>|<php>.*?</php>|<PHP>.*?</PHP>`)
	// dokuHeadingRE: "====== Title ======" (2 the title); six "=" are a
	// level 1 heading, two a level 5.
	dokuHeadingRE = regexp.MustCompile(`^[ \t]*(={2,})[ \t]*(.*?)[ \t]*={2,}[ \t]*$`)
	maskedRE      = regexp.MustCompile("\uE000(\\d+)\uE001")
	blockMarkRE   = regexp.MustCompile("^\uE000(\\d+)\uE001$")
	heldRE        = regexp.MustCompile("\uE002(\\d+)\uE003")
	// dokuListRE: a list item, two spaces (or a tab) a level, "*" a
	// bullet, "-" a number.
	dokuListRE = regexp.MustCompile(`^([ \t]+)([*-])[ \t]*(.*)$`)
	dokuPreRE  = regexp.MustCompile(`^(?:  |\t)`)
	dokuQuote  = regexp.MustCompile(`^(>+)[ \t]?(.*)$`)
	dokuRuleRE = regexp.MustCompile(`^[ \t]*-{4,}[ \t]*$`)
	// noteRE: the note plugin's box, <note>, <note tip> …: a callout.
	noteRE = regexp.MustCompile(`^<note(?:[ \t]+(\w+))?>(.*)$`)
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
			return headingText(g[2], held)
		}
	}
	return ""
}

// headingText: a heading's text as written (dokuHeadingRE's in text
// masked by maskVerbatim, held what it holds), on one line: what it holds
// as written may span lines, and a title or a link's section must not,
// or its link ends there and the text after stands as markdown.
func headingText(masked string, held []string) string {
	return strings.Map(func(r rune) rune {
		if mdtext.LineBreak(r) {
			return ' '
		}
		return r
	}, unmark(masked, maskedRE, held))
}

var mdSubheadingRE = regexp.MustCompile(`^#{2,6} (.*)$`)

// titled: text with a level 1 heading, the page's title: its first line
// made one when it is the heading the title comes from (first, as the
// page writes it), else "# title" on top (a DokuWiki has no
// frontmatter).
func titled(text, title, first string) string {
	lines := mdtext.SplitLines(text)
	for i, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		if g := mdSubheadingRE.FindStringSubmatch(mdtext.LineBody(l)); g != nil && first != "" && g[1] == first {
			lines[i] = "# " + strings.TrimLeft(l, "#")[1:]
			return strings.Join(lines, "")
		}
		break
	}
	head := "# " + escapeText(title) + "\n"
	if rest := strings.TrimLeft(text, "\n"); rest != "" {
		head += "\n" + rest
	}
	return head
}

// dokuPage: one page's conversion: what was held as written (held) and
// what it becomes (conv), the footnotes' texts ([^1] first).
type dokuPage struct {
	d     *dokuwiki
	n     *note
	held  []string
	conv  []string
	fence []bool // whether conv is a code block, on its own line
	notes []string
	first string // the first heading's text as written, the title's
}

// text: n's text as its page holds it. A page without a level 1 heading
// gets its title as one (titled).
func (d *dokuwiki) text(n *note) string {
	p := &dokuPage{d: d, n: n}
	text := p.blocks(mdtext.SplitLines(p.mask(n.raw))) + p.footnotes()
	if !hasH1(text) {
		text = titled(text, n.title, p.first)
	}
	return unmark(text, maskedRE, p.conv)
}

// lost reports what of the page has no equivalent, once a page.
func (p *dokuPage) lost(what, why string) {
	p.d.add(&p.d.rep.Lost, fmt.Sprintf("%s: %s, %s", code(p.n.src), what, why))
}

// mask: raw with what DokuWiki takes as written held aside; a block of
// code (<code>, <file>, <html>, <php>) has its mark alone on its line, as
// DokuWiki shows it apart from the text around it.
func (p *dokuPage) mask(raw string) string {
	var b strings.Builder
	last := 0
	for _, m := range verbatimRE.FindAllStringIndex(raw, -1) {
		held := raw[m[0]:m[1]]
		md, block := p.verbatim(held)
		p.held, p.conv, p.fence = append(p.held, held), append(p.conv, md), append(p.fence, block)
		before := raw[last:m[0]]
		if block {
			if line := before[strings.LastIndex(before, "\n")+1:]; strings.TrimSpace(line) == "" {
				before = before[:len(before)-len(line)]
			} else {
				before = strings.TrimRight(before, " \t") + "\n"
			}
		}
		b.WriteString(before + "\uE000" + strconv.Itoa(len(p.held)-1) + "\uE001")
		last = m[1]
		if block {
			after := strings.TrimLeft(raw[m[1]:], " \t")
			if last = len(raw) - len(after); after != "" && after[0] != '\n' && after[0] != '\r' {
				b.WriteString("\n")
			}
		}
	}
	b.WriteString(raw[last:])
	return b.String()
}

// verbatim: what held, something DokuWiki takes as written, becomes, and
// whether it is a block: <code> and <file> a fenced code block in their
// language, <html> and <php> one too (never raw HTML), <nowiki> and %%
// their text, escaped so markdown shows it as written.
func (p *dokuPage) verbatim(held string) (string, bool) {
	switch {
	case strings.HasPrefix(held, "%%"):
		return literal(held[2 : len(held)-2]), false
	case strings.HasPrefix(held, "<nowiki>"):
		return literal(held[len("<nowiki>") : len(held)-len("</nowiki>")]), false
	}
	open := strings.IndexByte(held, '>')
	tag, attrs, _ := strings.Cut(held[1:open], " ")
	body := held[open+1 : strings.LastIndex(held, "</")]
	info := strings.ToLower(tag)
	if info == "code" || info == "file" {
		info = codeInfo(attrs)
	} else {
		p.lost(code("<"+tag+">"), "raw HTML or PHP, is a code block")
	}
	return fenced(info, strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(body, "\r"), "\n"), "\n")), true
}

// codeInfo: a fenced block's info string of <code>'s attributes
// ("php a.php"): the language, the file's name after it; none for "-"
// (no language); options in brackets go.
func codeInfo(attrs string) string {
	var kept []string
	// A backtick in a backtick fence's info would make it no fence.
	for _, f := range strings.Fields(strings.ReplaceAll(attrs, "`", "")) {
		if !strings.HasPrefix(f, "[") {
			kept = append(kept, f)
		}
	}
	if len(kept) == 0 || kept[0] == "-" {
		return ""
	}
	return strings.Join(kept, " ")
}

// fenced: body as a fenced code block of info, its fence longer than any
// run of backticks in it.
func fenced(info, body string) string {
	longest, run := 2, 0
	for _, c := range body {
		if c == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", longest+1)
	if body != "" && !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	return fence + info + "\n" + body + fence
}

// mdOut: the markdown of a page's blocks; a list, a table, a quote and
// the rest stand apart from the text around them by a blank line.
type mdOut struct {
	b     strings.Builder
	apart bool // the last block wants a blank line before what follows
}

func (o *mdOut) gap() {
	if s := o.b.String(); s != "" && !strings.HasSuffix(s, "\n\n") {
		o.b.WriteString("\n")
	}
}

// text writes a line of text.
func (o *mdOut) text(line string) {
	if o.apart && line != "" {
		o.gap()
	}
	o.apart = false
	o.b.WriteString(line + "\n")
}

// block writes a block's lines apart from what is around them.
func (o *mdOut) block(lines ...string) {
	o.gap()
	for _, l := range lines {
		o.b.WriteString(l + "\n")
	}
	o.apart = true
}

// blocks: lines as markdown.
func (p *dokuPage) blocks(lines []string) string {
	o := &mdOut{}
	for i := 0; i < len(lines); {
		i = p.block(lines, i, o)
	}
	return o.b.String()
}

// block writes the block that starts at lines[i] to o and returns the
// index of the line after it.
func (p *dokuPage) block(lines []string, i int, o *mdOut) int {
	body := mdtext.LineBody(lines[i])
	switch {
	case strings.TrimSpace(body) == "":
		o.text("")
	case dokuHeadingRE.MatchString(body) && dokuHeadingRE.FindStringSubmatch(body)[2] != "":
		g := dokuHeadingRE.FindStringSubmatch(body)
		text := escapeText(g[2]) // nothing in a heading converted
		if p.first == "" {
			p.first = text
		}
		o.text(strings.Repeat("#", max(1, 7-min(len(g[1]), 6))) + " " + text)
	case listItem(body) != nil:
		return p.list(lines, i, o)
	case dokuPreRE.MatchString(body):
		return p.pre(lines, i, o)
	case body[0] == '>':
		return p.quote(lines, i, o)
	case dokuRuleRE.MatchString(body):
		if o.b.Len() == 0 {
			o.text("") // not frontmatter's "---" (a title on top takes it)
		}
		o.block("---")
	case body[0] == '^' || body[0] == '|':
		return p.table(lines, i, o)
	case noteRE.MatchString(body) && noteEnd(lines, i) >= 0:
		return p.note(lines, i, o)
	case p.codeMark(body):
		o.block(body)
	default:
		o.text(escapeStart(p.inline(body)))
	}
	return i + 1
}

// codeMark: whether body is the mark of a code block alone.
func (p *dokuPage) codeMark(body string) bool {
	g := blockMarkRE.FindStringSubmatch(body)
	if g == nil {
		return false
	}
	i, _ := strconv.Atoi(g[1])
	return p.fence[i]
}

// dokuItem: a list item's level (1 the top), whether it is numbered, its
// text.
type dokuItem struct {
	level    int
	numbered bool
	text     string
}

func listItem(body string) *dokuItem {
	g := dokuListRE.FindStringSubmatch(body)
	if g == nil {
		return nil
	}
	width := len(strings.ReplaceAll(g[1], "\t", "  "))
	if width < 2 {
		return nil
	}
	return &dokuItem{level: width / 2, numbered: g[2] == "-", text: g[3]}
}

// list: the list from lines[i], nested as markdown nests it: an item's
// children indented to its text, a level DokuWiki skips not skipped.
func (p *dokuPage) list(lines []string, i int, o *mdOut) int {
	var out []string
	var widths []int // the open levels' markers' widths
	for ; i < len(lines); i++ {
		it := listItem(mdtext.LineBody(lines[i]))
		if it == nil {
			break
		}
		widths = widths[:min(it.level, len(widths)+1)-1]
		indent := 0
		for _, w := range widths {
			indent += w
		}
		marker := "- "
		if it.numbered {
			marker = "1. "
		}
		widths = append(widths, len(marker))
		out = append(out, strings.Repeat(" ", indent)+marker+escapeStart(p.inline(it.text)))
	}
	o.block(out...)
	return i
}

// pre: the preformatted text from lines[i] (indented, not a list) as a
// code block, its indent gone.
func (p *dokuPage) pre(lines []string, i int, o *mdOut) int {
	var body []string
	for ; i < len(lines); i++ {
		b := mdtext.LineBody(lines[i])
		if !dokuPreRE.MatchString(b) || listItem(b) != nil || strings.TrimSpace(b) == "" {
			break
		}
		body = append(body, unmark(strings.TrimPrefix(strings.TrimPrefix(b, "\t"), "  "), maskedRE, p.held))
	}
	o.block(fenced("", strings.Join(body, "\n")))
	return i
}

// quote: the quote from lines[i], ">>" a quote in a quote; a line at
// another level than the one before starts its own paragraph.
func (p *dokuPage) quote(lines []string, i int, o *mdOut) int {
	var out []string
	prev := 0
	for ; i < len(lines); i++ {
		g := dokuQuote.FindStringSubmatch(mdtext.LineBody(lines[i]))
		if g == nil {
			break
		}
		level := len(g[1])
		if prev != 0 && level != prev {
			out = append(out, strings.TrimSpace(strings.Repeat("> ", min(level, prev))))
		}
		out = append(out, strings.Repeat("> ", level)+escapeStart(p.inline(g[2])))
		prev = level
	}
	o.block(out...)
	return i
}

// noteEnd: the index of the line closing the note that opens at
// lines[i] (</note> at its end), -1 for none.
func noteEnd(lines []string, i int) int {
	for j := i; j < len(lines); j++ {
		b := strings.TrimSpace(mdtext.LineBody(lines[j]))
		if strings.HasSuffix(b, "</note>") {
			return j
		}
		if strings.Contains(b, "</note>") || j > i && noteRE.MatchString(b) {
			break // a note in a note isn't one: so each line is looked at once
		}
	}
	return -1
}

// note: the note plugin's box from lines[i] as a callout of its kind
// (tip, important, warning, else a note; calloutKinds), its text
// converted as the page's.
func (p *dokuPage) note(lines []string, i int, o *mdOut) int {
	end := noteEnd(lines, i)
	inner := append([]string{}, lines[i:end+1]...)
	g := noteRE.FindStringSubmatch(mdtext.LineBody(inner[0]))
	kind := calloutKinds[strings.ToLower(g[1])]
	if kind == "" {
		kind = "NOTE"
	}
	inner[0] = g[2]
	last := strings.TrimSpace(mdtext.LineBody(inner[len(inner)-1]))
	inner[len(inner)-1] = strings.TrimSuffix(last, "</note>")
	out := []string{"> [!" + kind + "]"}
	// What was held put back first, so each line of a code block in the
	// note is in its quote too (else its fence ends the quote, its text
	// outside it, raw).
	for _, l := range strings.Split(unmark(strings.Trim(p.blocks(inner), "\n"), maskedRE, p.conv), "\n") {
		out = append(out, strings.TrimRight("> "+l, " "))
	}
	o.block(out...)
	return end + 1
}

// footnotes: the page's footnotes as markdown's, at its end.
func (p *dokuPage) footnotes() string {
	var b strings.Builder
	for i, text := range p.notes {
		fmt.Fprintf(&b, "\n[^%d]: %s\n", i+1, text)
	}
	return b.String()
}
