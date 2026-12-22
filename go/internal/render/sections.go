// Headings and sections as the parser finds them, for the ✎s, the editor,
// the MCP tools and search (PageHeadings, PageSections, FindSection).

package render

// A page's sections, as the section editor cuts them and the ✎ buttons count
// them. Both go by the markdown parser's headings (sectionHeading), so the
// Nth ✎ opens the Nth section, whatever else the page holds. The ranges
// count characters, as the editor does.

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"

	"zonewiki/internal/mdtext"
)

// sectionHeading: a heading that starts a section: a ## or ### directly in
// the page, not one in a quote, a list or a footnote, where a section's text
// would start halfway through that block.
func sectionHeading(n *ast.Heading) bool {
	return (n.Level == 2 || n.Level == 3) && n.Parent() != nil && n.Parent().Kind() == ast.KindDocument
}

// PageHeading: a heading directly in a text, as the parser reads it: its
// level and text, the offset of the line it starts on and of what follows it.
type PageHeading struct {
	Level       int
	Text        string
	Start, Body int
}

var atxLineRE = regexp.MustCompile(`^ {0,3}#{1,6}(?:[ \t\r\n]|$)`)

// parsed: src as the block parser reads it, with nothing of a wiki (an
// empty Env), for what looks at its nodes and renders nothing.
func parsed(src []byte) ast.Node {
	m := blockRenderers.Get().(*mdRenderer)
	defer blockRenderers.Put(m)
	m.transformer.env = &Env{}
	doc := m.md.Parser().Parse(text.NewReader(src))
	m.transformer.env = nil
	return doc
}

// HeadingsIn: the headings of markdown without frontmatter, not those in a
// quote, a list or a footnote.
func HeadingsIn(body string) []PageHeading {
	src := []byte(body)
	doc := parsed(src)
	lineEnd := func(at int) int {
		if i := strings.IndexByte(body[at:], '\n'); i >= 0 {
			return at + i + 1
		}
		return len(body)
	}
	var found []PageHeading
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		h, ok := n.(*ast.Heading)
		if !ok {
			continue
		}
		// Pos is where the heading's text or marks start, past any indent.
		pos := max(h.Pos(), 0)
		start := strings.LastIndexByte(body[:pos], '\n') + 1
		var words []string
		last := pos
		for i := range h.Lines().Len() {
			line := h.Lines().At(i)
			words = append(words, strings.TrimSpace(string(line.Value(src))))
			last = max(last, line.Stop-1)
		}
		after := lineEnd(last)
		if !atxLineRE.MatchString(body[start:]) { // setext: its underline too
			after = lineEnd(after)
		}
		found = append(found, PageHeading{h.Level, strings.Join(words, " "), start, after})
	}
	return found
}

// Opening: the first paragraph of markdown without frontmatter as plain
// text (plainWords), for a link's preview card; "" where it has none. It is
// one directly in the text that says something: no heading, list, table,
// quote, code or raw HTML, and no paragraph of images alone. With an
// anchor, the paragraph of the section whose heading has that id, up to
// the next heading of its level or higher, and the heading's own words;
// found false where no heading has it, and then no text either. without
// takes out of the words what stands in body for something else (the web's
// tokens of a page's embeds); nil: nothing does.
func Opening(body, anchor string, without func(words string) string) (heading, words string, found bool) {
	src := []byte(body)
	level := 0 // the section's heading's, once it is found
	for n := parsed(src).FirstChild(); n != nil; n = n.NextSibling() {
		switch n := n.(type) {
		case *ast.Heading:
			if level > 0 && n.Level <= level {
				return heading, "", true
			}
			if id, ok := n.AttributeString("id"); level == 0 && anchor != "" && ok && id == anchor {
				heading, level = plainWords(n, src, without), n.Level
			}
		case *ast.Paragraph:
			if anchor != "" && level == 0 {
				continue
			}
			if words = plainWords(n, src, without); words != "" {
				return heading, words, true
			}
		}
	}
	return heading, "", anchor == "" || level > 0
}

// plainWords: what a block says as plain text, by its parsed nodes: each
// link its words, never its target; a bare address its host alone; no
// image, nor the link in place of one on another site, whose words can be
// its address; no raw HTML; a line break or a run of spaces one space;
// through without, if any (Opening).
func plainWords(block ast.Node, src []byte, without func(words string) string) string {
	var b strings.Builder
	_ = ast.Walk(block, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Image:
			return ast.WalkSkipChildren, nil
		case *ast.Link:
			if class, _ := n.AttributeString("class"); class == "external-image" {
				return ast.WalkSkipChildren, nil
			}
		case *ast.AutoLink:
			host, _ := urlHost(string(n.URL(src)))
			b.WriteString(host)
			return ast.WalkSkipChildren, nil
		}
		b.WriteString(nodeWords(n, src))
		if t, ok := n.(*ast.Text); ok && (t.SoftLineBreak() || t.HardLineBreak()) {
			b.WriteByte(' ')
		}
		return ast.WalkContinue, nil
	})
	words := b.String()
	if without != nil {
		words = without(words)
	}
	return strings.Join(strings.Fields(words), " ")
}

// PageHeadings: the headings of a page; offsets are into content. The
// frontmatter is no markdown: a page's render leaves it out too.
func PageHeadings(content string) []PageHeading {
	_, body := mdtext.ParseFrontmatter(content)
	offset := len(content) - len(body)
	found := HeadingsIn(body)
	for i := range found {
		found[i].Start += offset
		found[i].Body += offset
	}
	return found
}

// StartsSection: PageHeadings has only headings directly in the page, so its
// level tells (sectionHeading, for the parser's nodes).
func (h PageHeading) StartsSection() bool { return h.Level == 2 || h.Level == 3 }

// PageSections cuts content at its sections: [preamble, section1, section2,
// …]. The preamble holds the frontmatter; the parts join to content again.
func PageSections(content string) []string {
	var sections []string
	cut := 0
	for _, h := range PageHeadings(content) {
		if h.StartsSection() {
			sections = append(sections, content[cut:h.Start])
			cut = h.Start
		}
	}
	return append(sections, content[cut:])
}

// SectionRange: the start and end (characters) of section idx (1-based; 0,
// the preamble, is no section); ok false for an invalid index.
func SectionRange(content string, idx int) (start, end int, ok bool) {
	sections := PageSections(content)
	if idx < 1 || idx > len(sections)-1 {
		return 0, 0, false
	}
	for _, s := range sections[:idx] {
		start += utf8.RuneCountInString(s)
	}
	return start, start + utf8.RuneCountInString(sections[idx]), true
}

// FindSection: the section meant by a number from an older look at the page
// and by the key of its heading line then (HeadingKey): that number if its
// heading still has the key, else the one section whose heading has it (a
// section added above moves the numbers). ok false if none, or several and
// the number isn't one of them. Idx 0 goes by the key alone.
func FindSection(content string, idx int, key string) (found, start, end int, ok bool) {
	at, matches := 0, 0
	for i, section := range PageSections(content) {
		size := utf8.RuneCountInString(section)
		if i > 0 && HeadingKey(mdtext.FirstLine(section)) == key {
			if i == idx {
				return i, at, at + size, true
			}
			found, start, end = i, at, at+size
			matches++
		}
		at += size
	}
	return found, start, end, matches == 1
}

// SpliceIntoPage: content with text in the place of the section that had
// heading at number idx. ok false, and text added at the page's end, when
// that section can't be told: nothing of the page is replaced then.
func SpliceIntoPage(content string, idx int, heading, text string) (merged string, ok bool) {
	_, start, end, found := FindSection(content, idx, HeadingKey(heading))
	if !found {
		return strings.TrimRight(content, "\r\n") + "\n\n" + strings.TrimRight(text, "\r\n") + "\n", false
	}
	merged, _, _, _, _ = mdtext.SpliceSection(&content, mdtext.ContentHash(content), start, end, text)
	return merged, true
}

// SectionKeys: a key per section of a page, for its ✎ link, by which a link
// from a page view loaded before the page changed still finds its section
// (editViewOf). The headings are the page's (PageHeadings).
func SectionKeys(content string, headings []PageHeading) []string {
	var keys []string
	for _, h := range headings {
		if h.StartsSection() {
			keys = append(keys, HeadingKey(mdtext.FirstLine(content[h.Start:])))
		}
	}
	return keys
}

// HeadingKey: a short hash of a section's heading line (mdtext.FirstLine). A section
// always has a heading line, so the key of an empty one matches none.
func HeadingKey(line string) string { return mdtext.ContentHash(line)[:8] }
