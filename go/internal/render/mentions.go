// @name in a text: its parser and the chip around it.

package render

import (
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// A mention (@name; Mentions on pages in docs/spec/navigation.md) is an
// inline of its own, parsed where goldmark parses inlines, so code spans,
// math, raw HTML and a mail address keep their @ as text. It is what
// tasklogic.MentionRE (go/internal/tasklogic/tasklogic.go) finds in the text: @ after a space, a bracket or
// a line's start, then a name. The node holds the text as its child, so
// whatever reads a heading's or a link's text reads the name as written;
// the renderer puts a chip around it where Env.Mention says the name is a
// user's who is told, and nothing where it doesn't.

var kindMention = ast.NewNodeKind("ZoneMention")

// mentionNode: @Name, the text itself its child: a goldmark node (Kind,
// Dump).
type mentionNode struct {
	ast.BaseInline
	Name string // without the @, lowercase
}

func (n *mentionNode) Kind() ast.NodeKind         { return kindMention }
func (n *mentionNode) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

// mentionExtension adds mentionParser to a goldmark parser (Extend: a
// goldmark.Extender).
type mentionExtension struct{}

func (mentionExtension) Extend(m goldmark.Markdown) {
	m.Parser().AddOptions(parser.WithInlineParsers(util.Prioritized(mentionParser{}, 950)))
}

// mentionParser reads an @name where one may begin (Trigger, Parse: a
// goldmark parser.InlineParser).
type mentionParser struct{}

func (mentionParser) Trigger() []byte { return []byte{'@'} }

func (mentionParser) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	// What may come before the @ (tasklogic.MentionRE): not a letter, so not a mail
	// address's.
	if before := block.PrecendingCharacter(); !unicode.IsSpace(before) && !strings.ContainsRune("([{>,;:", before) {
		return nil
	}
	line, seg := block.PeekLine()
	n := mentionNameLen(line[1:])
	if n == 0 {
		return nil
	}
	block.Advance(1 + n)
	node := &mentionNode{Name: strings.ToLower(string(line[1 : 1+n]))}
	node.AppendChild(node, ast.NewTextSegment(seg.WithStop(seg.Start+1+n)))
	return node
}

// mentionNameLen: how long the name b starts with is: a letter or digit,
// then letters, digits and "-" (a user's name, as tasklogic.MentionRE reads one).
func mentionNameLen(b []byte) int {
	n := 0
	for n < len(b) {
		c := b[n]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' && n > 0) {
			break
		}
		n++
	}
	return n
}

// mention: the chip around a name that tells its user, the reader's own
// name marked; any other @name is the text it was.
func (r *zoneRenderer) mention(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if r.env == nil || r.env.Mention == nil {
		return ast.WalkContinue, nil
	}
	chip, me := r.env.Mention(node.(*mentionNode).Name)
	switch {
	case !chip:
	case !entering:
		_, _ = w.WriteString("</span>")
	case me:
		_, _ = w.WriteString(`<span class="mention mention-me" title="That is you">`)
	default:
		_, _ = w.WriteString(`<span class="mention">`)
	}
	return ast.WalkContinue, nil
}
