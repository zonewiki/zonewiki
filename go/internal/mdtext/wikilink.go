// A wikilink taken apart and put together again.

package mdtext

import (
	"slices"
	"strings"
)

// Wikilink is a [[…]] taken apart: its page, #section and |label, each
// kept as written. String puts it together again (fmt.Stringer).
type Wikilink struct {
	Page, Section, Label string
	HasSection, HasLabel bool
}

// ParseWikilink takes apart m, a whole [[…]] (as WikilinkRE matches it).
func ParseWikilink(m string) Wikilink {
	target, label, bar := strings.Cut(m[2:len(m)-2], "|")
	page, section, hash := strings.Cut(target, "#")
	return Wikilink{page, section, label, hash, bar}
}

func (l Wikilink) String() string {
	s := "[[" + l.Page
	if l.HasSection {
		s += "#" + l.Section
	}
	if l.HasLabel {
		s += "|" + l.Label
	}
	return s + "]]"
}

// LinkSlug: the page a wikilink's page part (trimmed) names, as a page
// view resolves it: the name as written where isPage says a page has it
// (a file synced in, "Meeting Notes"), else its slug (ToSlug).
func LinkSlug(page string, isPage func(string) bool) string {
	if isPage(page) {
		return page
	}
	return ToSlug(page)
}

// LinkPointing: what PointLinksInto points a text's links by.
type LinkPointing struct {
	Folder   string                         // the space's folder they are pointed into
	Rendered func(i int, inner string) bool // whether the i-th [[inner]] of the body outside code (WikilinkRE on MaskCode's text) renders as a link (not in an indented block, say)
	Stays    func(page, slug string) bool   // whether a link to page (trimmed, as written; slug its ToSlug) stays: a page there, one no space's
}

// PointLinksInto: text with each wikilink of its body that renders as a
// link (lp.Rendered; not in frontmatter, code or math, nor escaped as
// \[[) and names a page by a bare path (not from the top, [[/idea]]:
// TopLink; not a [[task:…]] or [[tasks: …]]) pointed into lp.Folder, unless
// lp.Stays: [[idea]] is [[<folder>/idea|idea]], [[idea#Top]]
// [[<folder>/idea#Top|idea › Top]], so the link reads as before; a label
// and a section are kept. Returns text and the slugs pointed at, each
// once, in order.
func PointLinksInto(text string, lp LinkPointing) (string, []string) {
	if !strings.Contains(text, "[[") {
		return text, nil
	}
	head, body := "", text
	if _, b := ParseFrontmatter(text); b != text && strings.HasSuffix(text, b) {
		head, body = text[:len(text)-len(b)], b
	}
	var pointed []string
	var out strings.Builder
	masked, stash := MaskCode(body)
	last := 0
	for i, ix := range WikilinkRE.FindAllStringIndex(masked, -1) {
		m := masked[ix[0]:ix[1]]
		if ix[0] > 0 && masked[ix[0]-1] == '\\' || !lp.Rendered(i, strings.ReplaceAll(UnmaskCode(m[2:len(m)-2], stash), `\|`, "|")) {
			continue
		}
		link, target := pointLink(m, lp)
		if target == "" {
			continue
		}
		out.WriteString(masked[last:ix[0]])
		out.WriteString(link)
		last = ix[1]
		if !slices.Contains(pointed, target) {
			pointed = append(pointed, target)
		}
	}
	if pointed == nil {
		return text, nil
	}
	out.WriteString(masked[last:])
	return head + UnmaskCode(out.String(), stash), pointed
}

// pointLink: the wikilink m pointed into lp.Folder and the page it points
// at; "" where it stays as it is (PointLinksInto).
func pointLink(m string, lp LinkPointing) (string, string) {
	l := ParseWikilink(m)
	page := strings.TrimSpace(l.Page)
	slug := ToSlug(page)
	if slug == "" || TopLink(page) || strings.Contains(m, "\n") || TaskEmbed(page) || lp.Stays(page, slug) {
		return m, ""
	}
	if !l.HasLabel {
		_, _, l.Label = SplitWikilink(m[2 : len(m)-2])
		l.HasLabel = true
	}
	target := lp.Folder + "/" + slug
	// A table's escaped pipe ([[idea\|Idea]]) stays escaped.
	l.Page = target + strings.Repeat("\\", len(l.Page)-len(strings.TrimRight(l.Page, "\\")))
	return l.String(), target
}

// TaskEmbed: a wikilink's page part (trimmed) is a task's embed, not a
// page's name: [[task:…]], [[tasks: …]], in any case. A walk that
// re-points page links leaves it (PointLinksInto, the format step's).
func TaskEmbed(page string) bool {
	lower := strings.ToLower(page)
	return strings.HasPrefix(lower, "task:") || strings.HasPrefix(lower, "tasks:")
}
