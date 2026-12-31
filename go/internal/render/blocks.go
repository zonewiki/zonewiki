// Callouts ("> [!NOTE]"), task items' checkboxes, parsed and written, and
// the date chips a task's metadata comments become.

package render

import (
	"bytes"
	"fmt"
	"strings"
	"zonewiki/internal/mdtext"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// alertTransformer: a blockquote whose first line is [!NOTE], [!TIP],
// [!IMPORTANT], [!WARNING] or [!CAUTION], alone on it, is a callout; the
// marker line goes. It looks at the line before inlines are parsed
// (Transform: a goldmark parser.ParagraphTransformer).
type alertTransformer struct{}

var alertTypes = map[string]bool{"NOTE": true, "TIP": true, "IMPORTANT": true, "WARNING": true, "CAUTION": true}

func (alertTransformer) Transform(p *ast.Paragraph, reader text.Reader, pc parser.Context) {
	bq, ok := p.Parent().(*ast.Blockquote)
	if !ok || bq.FirstChild() != p {
		return
	}
	first := p.Lines().At(0)
	line := strings.TrimSpace(string(first.Value(reader.Source())))
	if !strings.HasPrefix(line, "[!") || !strings.HasSuffix(line, "]") {
		return
	}
	kind := strings.ToUpper(line[2 : len(line)-1])
	if !alertTypes[kind] {
		return
	}
	bq.SetAttributeString("zone-alert", kind)
	rest := text.NewSegments()
	for i := 1; i < p.Lines().Len(); i++ {
		rest.Append(p.Lines().At(i))
	}
	if rest.Len() == 0 {
		bq.RemoveChild(bq, p)
		return
	}
	p.SetLines(rest)
}

// taskTransformer: a list item whose first paragraph starts "[ ]", "[x]" or
// "[X]" and then whitespace and text gets a checkbox; ticking the Nth
// toggles the Nth box the parser finds (taskItems in checkboxes.go).
// (goldmark's tasklist also takes "- [ ]" alone.) Transform: a goldmark
// parser.ParagraphTransformer.
type taskTransformer struct{}

func (taskTransformer) Transform(p *ast.Paragraph, reader text.Reader, pc parser.Context) {
	li, ok := p.Parent().(*ast.ListItem)
	if !ok || li.FirstChild() != p {
		return
	}
	first := p.Lines().At(0)
	v := first.Value(reader.Source())
	if len(v) < 4 || v[0] != '[' || v[2] != ']' || !strings.ContainsRune(" xX", rune(v[1])) ||
		v[3] != ' ' && v[3] != '\t' || len(bytes.TrimSpace(v[3:])) == 0 {
		return
	}
	// On the item: a tight list swaps the paragraph for a new TextBlock.
	li.SetAttributeString("zone-task", first.Start+1)
	p.Lines().Set(0, first.WithStart(first.Start+3))
}

var kindCheckbox = ast.NewNodeKind("ZoneCheckbox")

// checkbox: a task item's box, ticked or not, before its text, and where
// its mark (the character between the brackets) is in the source: a goldmark
// node (Kind, Dump).
type checkbox struct {
	ast.BaseInline
	Checked bool
	Mark    int
}

func (n *checkbox) Kind() ast.NodeKind         { return kindCheckbox }
func (n *checkbox) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

func (r *zoneRenderer) blockquote(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	kind := attr(node, "zone-alert")
	switch {
	case kind != "" && entering:
		fmt.Fprintf(w, "<div class=\"markdown-alert markdown-alert-%s\">\n<p class=\"markdown-alert-title\">%s</p>\n",
			strings.ToLower(kind), kind[:1]+strings.ToLower(kind[1:]))
	case kind != "":
		w.WriteString("</div>\n")
	case entering:
		w.WriteString("<blockquote>\n")
	default:
		w.WriteString("</blockquote>\n")
	}
	return ast.WalkContinue, nil
}

func (r *zoneRenderer) checkbox(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		checked := ""
		if node.(*checkbox).Checked {
			checked = ` checked="checked"`
		}
		// The space is the one after "[ ]", which goldmark trims off the text.
		fmt.Fprintf(w, `<input class="task-list-item-checkbox" type="checkbox"%s /> `, checked)
	}
	return ast.WalkContinue, nil
}

// Task metadata comments (mdtext.TaskMetaSrcRE, mdtext.TaskDoneOnlyRE) as
// date chips; a done chip names who ticked the box when that wasn't the
// reader. The name is one mdtext.tickerName matches: nothing to escape.
func taskDates(s, reader string) string {
	chip := func(kind, title, d string) string {
		return fmt.Sprintf(`<span class="task-date task-date-%s" title="%s %s">%s</span>`, kind, title, d, mdtext.RunePrefix(d, 10))
	}
	done := func(d, by string) string {
		if by == "" || by == reader {
			return chip("done", "Done", d)
		}
		return fmt.Sprintf(`<span class="task-date task-date-done" title="Done %s by %s">%s · <span class="task-date-by">%s</span></span>`,
			d, by, mdtext.RunePrefix(d, 10), by)
	}
	s = mdtext.TaskMetaSrcRE.ReplaceAllStringFunc(s, func(m string) string {
		g := mdtext.TaskMetaSrcRE.FindStringSubmatch(m)
		out := chip("created", "Created", g[1])
		if g[2] != "" {
			out += done(g[2], g[3])
		}
		return out
	})
	return mdtext.TaskDoneOnlyRE.ReplaceAllStringFunc(s, func(m string) string {
		g := mdtext.TaskDoneOnlyRE.FindStringSubmatch(m)
		return done(g[1], g[2])
	})
}
