// A wikilink taken apart and put together again.

package mdtext

import (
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

// OwnName: l with a label where it has none and names folders or a space:
// the page's own name, the last of them, so that its words say nothing of
// where the page is.
func (l Wikilink) OwnName() Wikilink {
	page := strings.TrimSpace(l.Page)
	if l.HasLabel || !strings.Contains(page, "/") {
		return l
	}
	l.Label, l.HasLabel = page[strings.LastIndex(page, "/")+1:], true
	if section := strings.TrimSpace(l.Section); section != "" {
		l.Label += " › " + section
	}
	return l
}

// TaskEmbed: a wikilink's page part (trimmed) is a task's embed, not a
// page's name: [[task:…]], [[tasks: …]], in any case. A walk that
// re-points page links leaves it (a move's).
func TaskEmbed(page string) bool {
	lower := strings.ToLower(page)
	return strings.HasPrefix(lower, "task:") || strings.HasPrefix(lower, "tasks:")
}
