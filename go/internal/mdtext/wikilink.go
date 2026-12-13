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

// PointLinksInto: text with each wikilink outside code that names a page
// by a bare path (not from the top with a leading "/", not a [[task:…]]
// or [[tasks: …]]) pointed into folder, unless stays says its slug stays
// (a page there, one no space's): [[idea]] is [[<folder>/idea|idea]],
// [[idea#Top]] [[<folder>/idea#Top|idea › Top]], so the link reads as
// before; a label and a section are kept. Returns text and the slugs
// pointed at, each once, in order.
func PointLinksInto(text, folder string, stays func(slug string) bool) (string, []string) {
	if !strings.Contains(text, "[[") {
		return text, nil
	}
	var pointed []string
	masked, stash := MaskCode(text)
	masked = WikilinkRE.ReplaceAllStringFunc(masked, func(m string) string {
		l := ParseWikilink(m)
		page := strings.TrimSpace(l.Page)
		lower := strings.ToLower(page)
		slug := ToSlug(page)
		if slug == "" || strings.HasPrefix(page, "/") || strings.Contains(m, "\n") ||
			strings.HasPrefix(lower, "task:") || strings.HasPrefix(lower, "tasks:") || stays(slug) {
			return m
		}
		if !l.HasLabel {
			_, _, l.Label = SplitWikilink(m[2 : len(m)-2])
			l.HasLabel = true
		}
		target := folder + "/" + slug
		// A table's escaped pipe ([[idea\|Idea]]) stays escaped.
		l.Page = target + strings.Repeat("\\", len(l.Page)-len(strings.TrimRight(l.Page, "\\")))
		if !slices.Contains(pointed, target) {
			pointed = append(pointed, target)
		}
		return l.String()
	})
	if pointed == nil {
		return text, nil
	}
	return UnmaskCode(masked, stash), pointed
}
