// A link's target that the render left as text (in an HTML block, or with a
// blank in it) taken out of the words strangers get (strangers.go): the
// page shows its readers the link's words, and strangers no address.

package render

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// openTarget: the "(…)" after a link's "]" that a text is in: how many "("
// are open, and whether it is in the target's "<…>" or its title's quotes.
type openTarget struct {
	depth        int
	angle, title bool
	last         rune // the character before
}

func (t *openTarget) open() bool { return t.depth > 0 }

// cut: text, the next between two tags, without the targets in it. One that
// never closes runs to the end of its paragraph.
func (t *openTarget) cut(text string) string {
	var b strings.Builder
	for text != "" {
		if !t.open() {
			before, _, found := strings.Cut(text, "](")
			b.WriteString(before)
			if !found {
				break
			}
			b.WriteString("]")
			text = text[len(before)+2:]
			*t = openTarget{depth: 1, last: '('}
			continue
		}
		r, n := utf8.DecodeRuneInString(text)
		if r == '\n' && strings.HasPrefix(strings.TrimLeft(text[n:], " \t\r"), "\n") {
			*t = openTarget{}
			continue
		}
		text = text[n:]
		t.next(r, strings.HasPrefix(text, ")"))
	}
	return b.String()
}

// next: past r, a character of the target; closes: a ")" follows it.
func (t *openTarget) next(r rune, closes bool) {
	blank := t.last == ' ' || t.last == '\n' || t.last == '\t'
	switch {
	case t.angle:
		t.angle = r != '>'
	case t.title:
		t.title = !closes || !strings.ContainsRune("\"'”’“‘", r)
	case r == '<' && t.last == '(' && t.depth == 1:
		t.angle = true
	case blank && strings.ContainsRune("\"'“‘”’„", r):
		t.title = true
	case r == '(':
		t.depth++
	case r == ')':
		t.depth--
	}
	t.last = r
}

// definedTargetRE: a line that defines a reference and was left as text
// ("[plan]: ../plan.md 'Our plan'"): group 1 is what stays of it.
var definedTargetRE = regexp.MustCompile(`(?m)^([ \t]*\[[^\]\n]+\]:)[ \t]*(?:<[^>\n]*>|[^\s<]*(?:/|\.\w)[^\s<]*)(?:[ \t]+["'“‘(][^\n]*)?[ \t]*$`)
