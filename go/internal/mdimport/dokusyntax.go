// A DokuWiki page's text as markdown (A DokuWiki in docs/spec/editor.md):
// what DokuWiki takes as written (<code>, <file>, <nowiki>, %%…%%, <html>,
// <php>) is held aside first, a mark in its place, then a pass over the
// lines block by block (headings, lists, preformatted text, quotes, rules,
// tables in dokutable.go, notes), each line's text through the reader in
// dokuread.go, which reads a mark where it stands. The output holds none.

package mdimport

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"zonewiki/internal/mdtext"
)

var (
	// verbatimRE: what DokuWiki shows as written, on one line or several;
	// or a target or a bare URL, which DokuWiki takes first: "%%" or
	// <nowiki> in one is part of it, not held aside (isVerbatim).
	verbatimRE = regexp.MustCompile(`(?s)` + linkTarget + `|` + mediaTarget + `|[A-Za-z0-9+.-]://[^\s<>"\[\]{}|()',;]*|<code\b[^>]*>.*?</code>|<file\b[^>]*>.*?</file>|<nowiki>.*?</nowiki>|%%.*?%%|<html>.*?</html>|<HTML>.*?</HTML>|<php>.*?</php>|<PHP>.*?</PHP>`)
	// dokuHeadingRE: "====== Title ======" (2 the title); six "=" are a
	// level 1 heading, two a level 5.
	dokuHeadingRE = regexp.MustCompile(`^[ \t]*(={2,})[ \t]*(.*?)[ \t]*={2,}[ \t]*$`)
	maskedRE      = regexp.MustCompile(markOpen + `(\d+)` + markClose)
	blockMarkRE   = regexp.MustCompile("^" + markOpen + `(\d+)` + markClose + "$")
	// dokuListRE: a list item, two spaces (or a tab) a level, "*" a
	// bullet, "-" a number.
	dokuListRE = regexp.MustCompile(`^([ \t]+)([*-])[ \t]*(.*)$`)
	dokuPreRE  = regexp.MustCompile(`^(?:  |\t)`)
	dokuQuote  = regexp.MustCompile(`^(>+)[ \t]?(.*)$`)
	dokuRuleRE = regexp.MustCompile(`^[ \t]*-{4,}[ \t]*$`)
	// noteRE: the note plugin's box, <note>, <note tip> …: a callout.
	noteRE = regexp.MustCompile(`^<note(?:[ \t]+(\w+))?>(.*)$`)
)

// isVerbatim: whether m, a match of verbatimRE, is text as written.
func isVerbatim(m string) bool { return m[0] == '<' || m[0] == '%' }

// maskVerbatim: text with what DokuWiki takes as written held aside, a
// mark in its place, and what was held.
func maskVerbatim(text string) (string, []string) {
	var held []string
	return verbatimRE.ReplaceAllStringFunc(text, func(m string) string {
		if !isVerbatim(m) {
			return m
		}
		held = append(held, m)
		return markOpen + strconv.Itoa(len(held)-1) + markClose
	}), held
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

// oneLine: s with its line breaks as spaces.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if mdtext.LineBreak(r) {
			return ' '
		}
		return r
	}, s)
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
	return oneLine(unmark(masked, held, asWritten))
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

// dokuPage: one page's conversion: what it holds as written (mask), the
// footnotes' texts ([^1] first).
type dokuPage struct {
	d     *dokuwiki
	n     *note
	held  []string
	notes []string
	first string // the first heading's text, the title's
}

// text: n's text as its page holds it. A page without a level 1 heading
// gets its title as one (titled).
func (d *dokuwiki) text(n *note) string {
	p := &dokuPage{d: d, n: n}
	text := p.blocks(mdtext.SplitLines(p.mask(n.raw))) + p.footnotes()
	for _, held := range p.held {
		if tag := rawTag(held); tag != "" {
			p.lost(code("<"+tag+">"), "raw HTML or PHP, is a code block")
		}
	}
	if !hasH1(text) {
		text = titled(text, n.title, p.first)
	}
	return text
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
		if !isVerbatim(held) {
			continue
		}
		block := isBlock(held)
		p.held = append(p.held, held)
		before := raw[last:m[0]]
		if block {
			if line := before[strings.LastIndex(before, "\n")+1:]; strings.TrimSpace(line) == "" {
				before = before[:len(before)-len(line)]
			} else {
				before = strings.TrimRight(before, " \t") + "\n"
			}
		}
		b.WriteString(before + markOpen + strconv.Itoa(len(p.held)-1) + markClose)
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

// rawTag: the tag of held when it is raw HTML or PHP, "" for all else.
func rawTag(held string) string {
	switch tag, _, _ := strings.Cut(held[1:], ">"); tag {
	case "html", "HTML", "php", "PHP":
		return tag
	}
	return ""
}

// codeBlock: held, a block of code, as a fenced code block: <code> and
// <file> in their language, <html> and <php> in one too (never raw HTML).
func codeBlock(held string) string {
	info := strings.ToLower(rawTag(held))
	if info == "" {
		info = codeInfo(held[len("<code"):strings.IndexByte(held, '>')])
	}
	body := strings.TrimPrefix(strings.TrimPrefix(heldText(held), "\r"), "\n")
	return fenced(info, strings.TrimSuffix(body, "\n"))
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
		text := escapeText(oneLine(p.shown(g[2]))) // nothing in a heading converted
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
	case p.codeMark(body) != "":
		o.block(codeBlock(p.codeMark(body)))
	default:
		o.text(escapeStart(p.inline(body)))
	}
	return i + 1
}

// codeMark: the block of code whose mark body is alone, "" for none.
func (p *dokuPage) codeMark(body string) string {
	if blockMarkRE.MatchString(body) {
		if held := p.written(body); isBlock(held) {
			return held
		}
	}
	return ""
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
		body = append(body, p.written(strings.TrimPrefix(strings.TrimPrefix(b, "\t"), "  ")))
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
	// Each line of a code block in the note is in its quote too (else its
	// fence ends the quote, its text outside it, raw).
	for _, l := range strings.Split(strings.Trim(p.blocks(inner), "\n"), "\n") {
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
