// A link's target that the render left as text (in an HTML block, or with a
// blank in it) taken out of the words strangers get (strangers.go): the
// page shows its readers the link's words, and strangers no address.

package render

import (
	gohtml "html"
	"regexp"
	"strings"
	"unicode/utf8"

	"zonewiki/internal/mdtext"
)

// openTarget: the "(…)" after a link's "]" that a text is in: how many "("
// are open, and whether it is in the target's "<…>" or its title's quotes.
type openTarget struct {
	depth        int
	angle, title bool
	last         rune // the character before
}

func (t *openTarget) open() bool { return t.depth > 0 }

// untargeted: text, the next between two tags, without the targets of links
// in it. t: the one it starts in, and then the one it ends in; ahead: what
// follows it.
func (w *strangerWalk) untargeted(t *openTarget, text string, ahead []byte) string {
	return definedTargetRE.ReplaceAllStringFunc(t.cut(text, ahead, w.namesUnopened), func(line string) string {
		m := definedTargetRE.FindStringSubmatch(line)
		if w.namesUnopened(m[2], linkTarget(m[3]+m[4])) {
			return m[1] + "[" + mdtext.AnotherPage + "]:"
		}
		return m[1] + "[" + m[2] + "]:"
	})
}

// cut: text without the targets in it. One that never closes runs to the
// end of its paragraph. A link's words that only say its target (says) and a
// picture's become the neutral ones, those whose target a browser takes for
// a tag ("](<Our plan.pdf>)"), the first of ahead, too.
func (t *openTarget) cut(text string, ahead []byte, says func(words, target string) bool) string {
	words := linkText{link: -1}
	from := 0 // where in text the target starts
	for at := 0; at < len(text); {
		if !t.open() {
			if at += words.next(text[at:]); strings.HasPrefix(text[at:], "(") && text[at-1] == ']' {
				at++
				from, *t = at, openTarget{depth: 1, last: '('}
				words.picture()
			}
			continue
		}
		r, n := utf8.DecodeRuneInString(text[at:])
		if r == '\n' && paragraphEnds(text[at+n:]) {
			*t = openTarget{}
		} else {
			at += n
			t.next(r, strings.HasPrefix(text[at:], ")"))
		}
		if !t.open() || at == len(text) {
			words.aimed(linkTarget(strings.TrimSuffix(text[from:at], ")")), says)
		}
	}
	if t.open() && from == len(text) {
		words.aimed(linkTarget(gohtml.UnescapeString(string(ahead[:min(len(ahead), maxTargetRead)]))), says)
	}
	return string(words.out)
}

// maxTargetRead: more bytes than a target with a file's name in it has.
const maxTargetRead = 2048

// paragraphEnds: a blank line starts text, what follows a line's end.
func paragraphEnds(text string) bool {
	return strings.HasPrefix(strings.TrimLeft(text, " \t\r"), "\n")
}

// linkText: text written without its links' targets.
type linkText struct {
	out  []byte
	open []int // where in out each "[" is that has no "]" yet
	link int   // … that of the last "]"; -1: it has none
}

// next writes the character text starts with, one after a "\" with it, and
// gives how long that is.
func (l *linkText) next(text string) int {
	l.out = append(l.out, text[0])
	switch text[0] {
	case '\\':
		if rest := text[1:]; strings.HasPrefix(rest, "[") || strings.HasPrefix(rest, "]") && !strings.HasPrefix(rest, "](") {
			l.out = append(l.out, rest[0])
			return 2
		}
	case '[':
		l.open = append(l.open, len(l.out)-1)
	case ']':
		l.link = -1
		if n := len(l.open); n > 0 {
			l.link, l.open = l.open[n-1], l.open[:n-1]
		}
	case '\n':
		if paragraphEnds(text[1:]) {
			l.open = l.open[:0]
		}
	}
	return 1
}

// picture: the last link, whose target follows, is a picture's if a "!" is
// before it: neutral words, as its alt text is often the file's name (anImage).
func (l *linkText) picture() {
	if l.link > 0 && l.out[l.link-1] == '!' {
		l.out = append(l.out[:l.link-1], "["+strings.Trim(anImage, "()")+"]"...)
		l.link = -1
	}
}

// aimed: the last link leads to target: neutral words if its own say no
// more. Longer ones than a target are no name, and links in links would each
// read all that is in them.
func (l *linkText) aimed(target string, says func(words, target string) bool) {
	if l.link >= 0 && len(l.out)-l.link <= maxTargetRead && says(string(l.out[l.link+1:len(l.out)-1]), target) {
		l.out = append(append(l.out[:l.link+1], mdtext.AnotherPage...), ']')
	}
	l.link = -1
}

// linkTarget: the target in s, what a link has in its "(…)" or a reference
// after its "]:", without its "<>" and its title.
func linkTarget(s string) string {
	s = strings.TrimSpace(s)
	if inside, ok := strings.CutPrefix(s, "<"); ok {
		inside, _, _ = strings.Cut(inside, ">")
		return inside
	}
	return targetTitleRE.ReplaceAllString(s, "")
}

var targetTitleRE = regexp.MustCompile(`\s+["'“‘”’„(][^\n]*$`)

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
// ("[plan]: ../plan.md 'Our plan'"), its target or its title on the next
// one or not: 1 the blanks before it, 2 its name, 3 its target, 4 one on the
// next line, which is no definition itself.
var definedTargetRE = regexp.MustCompile(`(?m)^([ \t]*)\[([^\]\n]+)\]:[ \t]*(?:(<[^>\n]*>|[^\s<]*(?:/|\.\w)[^\s<]*)|` +
	`\n[ \t]*(<[^>\n]*>|/[^\s<]*|[^\s<\[][^\s<]*(?:/|\.\w)[^\s<]*|\.\w[^\s<]*))(?:[ \t]*[ \t\n][ \t]*["'“‘(][^\n]*)?[ \t]*$`)
