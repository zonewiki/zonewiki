// A wikilink taken apart and put together again.

package mdtext

import (
	"regexp"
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

// OwnName: l with a label where its own says nothing and its page's name is
// written with folders or a space: the last of its names, so that its words
// say nothing of where the page is.
func (l Wikilink) OwnName() Wikilink {
	if l.HasLabel && strings.TrimSpace(l.Label) != "" {
		return l
	}
	page := strings.Trim(l.Page, "/ \t")
	name := strings.TrimSpace(page[strings.LastIndex(page, "/")+1:])
	if !l.HasLabel && name == strings.TrimSpace(l.Page) {
		return l
	}
	l.Label, l.HasLabel = name, true
	if section := strings.TrimSpace(l.Section); section != "" {
		l.Label = strings.TrimPrefix(name+" › "+section, " › ")
	}
	return l
}

// BracketLinks: where text (its code masked) has what is written as a
// wikilink, each from its "[[" to its "]]", brackets in it or not
// ("[[plan [old]]]", which is no link and still says its page), the
// outermost of nested ones; none over a blank line. Lists of numbers
// ("[[1, 2], [3, 4]]") are none.
func BracketLinks(text string) [][2]int {
	pair := bracketPairs(text)
	var found [][2]int
	shut := -1 // the first "]]" at or after i; len(text): none
	numbers := numberLists{text: text}
	for i := 0; i+1 < len(text); i++ {
		inner, ok := pair[i+1]
		if text[i] != '[' || text[i+1] != '[' {
			continue
		}
		if in, deeper := pair[i+2]; ok && deeper && in == inner-1 {
			continue // "[[[x]]]": the link starts at the next
		}
		end := inner + 2
		if outer, both := pair[i]; !ok || !both || outer != inner+1 {
			if shut < i {
				if shut = strings.Index(text[i:], "]]"); shut < 0 {
					return found
				}
				shut += i
			}
			if blankLineRE.MatchString(text[i:min(shut, i+maxLinkRead)]) {
				continue
			}
			end = shut + 2
		}
		if numbers.has(i+2, end-2) {
			continue
		}
		found = append(found, [2]int{i, end})
		i = end - 1
	}
	return found
}

// numberLists tells lists of numbers in a text, asked for from growing
// places: word is the first character there that none of them has, kept so
// that the text is read once.
type numberLists struct {
	text string
	word int
}

// has: text[from:to] is a list of numbers, brackets in it.
func (l *numberLists) has(from, to int) bool {
	if l.word < from {
		l.word = len(l.text) - len(strings.TrimLeft(l.text[from:], "0123456789 \t\r\n,.()[]"))
	}
	return l.word >= to && strings.ContainsAny(l.text[from:to], "[]")
}

// maxLinkRead: the most bytes a "[[" is followed for the blank line that
// ends its paragraph, so that many of them cost no more; past it, it is
// taken for a link.
const maxLinkRead = 4096

var blankLineRE = regexp.MustCompile(`\n[ \t\r]*\n`)

// bracketPairs: for each "[" of text the "]" that closes it, within its
// paragraph.
func bracketPairs(text string) map[int]int {
	pair := map[int]int{}
	var open []int
	blank := false // only blanks since the last line's end
	for i := range len(text) {
		switch c := text[i]; c {
		case '\n':
			if blank {
				open = open[:0]
			}
			blank = true
			continue
		case ' ', '\t', '\r':
			continue
		case '[':
			open = append(open, i)
		case ']':
			if n := len(open); n > 0 {
				pair[open[n-1]], open = i, open[:n-1]
			}
		}
		blank = false
	}
	return pair
}

// TaskEmbed: a wikilink's page part (trimmed) is a task's embed, not a
// page's name: [[task:…]], [[tasks: …]], in any case. A walk that
// re-points page links leaves it (a move's).
func TaskEmbed(page string) bool {
	lower := strings.ToLower(page)
	return strings.HasPrefix(lower, "task:") || strings.HasPrefix(lower, "tasks:")
}
