// Math: $…$ and $$…$$ kept as TeX for KaTeX in the browser.

package render

// Math in pages: $…$ inline, $$…$$ for display, on goldmark. The TeX is
// kept as written (no emphasis, typographer or escapes inside it) and goes
// out as text in a .math element, which js/figures.js renders with KaTeX
// in the browser; without it, the TeX shows as written. A ```math fence is
// display math too. Package mdtext holds what is math in a text (InlineMath, MathFence),
// so it agrees with the parser: mdtext.FencedLines counts a
// $$ block as a fence (sections, checkboxes), mdtext.MaskCode masks math with a
// [[ in it as it masks code (no wikilinks in it), mdtext.PlainHeading keeps its
// TeX (anchors).

import (
	"bytes"
	"zonewiki/internal/mdtext"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var kindMathInline = ast.NewNodeKind("ZoneMathInline")
var kindMathBlock = ast.NewNodeKind("ZoneMathBlock")

// mathInline: $tex$, or $$tex$$ in running text (Display): a goldmark
// node (Kind, Dump).
type mathInline struct {
	ast.BaseInline
	TeX     []byte
	Display bool
}

func (n *mathInline) Kind() ast.NodeKind         { return kindMathInline }
func (n *mathInline) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

// mathBlock: lines between a $$ line and the next line ending in $$
// (closed: $$tex$$ on one line, done when opened): a goldmark node (Kind,
// Dump), raw (IsRaw: its lines are TeX, not markdown).
type mathBlock struct {
	ast.BaseBlock
	closed bool
}

func (n *mathBlock) Kind() ast.NodeKind         { return kindMathBlock }
func (n *mathBlock) IsRaw() bool                { return true }
func (n *mathBlock) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

// mathExtension adds the parsers; block: $$ lines too (not in a render of
// one paragraph's inline content). Extend: a goldmark.Extender.
type mathExtension struct{ block bool }

func (e mathExtension) Extend(m goldmark.Markdown) {
	m.Parser().AddOptions(parser.WithInlineParsers(util.Prioritized(mathInlineParser{}, 150)),
		parser.WithASTTransformers(util.Prioritized(mathFenceTransformer{}, 900)))
	if e.block {
		// Before the paragraph (1000) and the fenced code (700) parsers.
		m.Parser().AddOptions(parser.WithBlockParsers(util.Prioritized(mathBlockParser{}, 690)))
	}
}

// mathInlineParser reads $tex$ and $$tex$$ in running text (Trigger,
// Parse: a goldmark parser.InlineParser).
type mathInlineParser struct{}

func (mathInlineParser) Trigger() []byte { return []byte{'$'} }

func (mathInlineParser) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	line, _ := block.PeekLine()
	n, open := mdtext.InlineMath(string(line))
	if n == 0 {
		return nil
	}
	block.Advance(n)
	tex := bytes.Clone(line[open : n-open])
	// In a table cell \| is the cell's pipe, as goldmark reads it in code.
	if inTableCell(parent) {
		tex = bytes.ReplaceAll(tex, []byte(`\|`), []byte("|"))
	}
	return &mathInline{TeX: tex, Display: open == 2}
}

// mathBlockParser: a line of only $$ (up to three spaces before it) opens
// display math, which runs to a line ending in $$ (or the end, as an
// unclosed fence does); $$tex$$ alone on its line is display math in one.
// A paragraph line that only starts with $$ ("$$100 bills") stays text.
// Its methods are a goldmark parser.BlockParser's.
type mathBlockParser struct{}

func (mathBlockParser) Trigger() []byte { return []byte{'$'} }

func (mathBlockParser) Open(parent ast.Node, reader text.Reader, pc parser.Context) (ast.Node, parser.State) {
	line, seg := reader.PeekLine()
	opens, whole := mdtext.MathFence(string(line))
	if !opens && !whole {
		return nil, parser.NoChildren
	}
	node := &mathBlock{closed: whole}
	if whole {
		start := seg.Start + bytes.Index(line, []byte("$$")) + 2
		end := seg.Start + bytes.LastIndex(line, []byte("$$"))
		node.Lines().Append(text.NewSegment(start, end))
	}
	reader.AdvanceToEOL()
	return node, parser.NoChildren
}

func (mathBlockParser) Continue(node ast.Node, reader text.Reader, pc parser.Context) parser.State {
	if node.(*mathBlock).closed {
		return parser.Close
	}
	line, seg := reader.PeekLine()
	if mdtext.MathFenceEnd(string(line)) {
		trimmed := bytes.TrimRight(line, " \t\r\n")
		if before := bytes.TrimSpace(trimmed[:len(trimmed)-2]); len(before) > 0 {
			node.Lines().Append(text.NewSegment(seg.Start, seg.Start+len(trimmed)-2))
		}
		reader.AdvanceToEOL()
		return parser.Close
	}
	node.Lines().Append(seg)
	reader.AdvanceToEOL()
	return parser.Continue | parser.NoChildren
}

func (mathBlockParser) Close(node ast.Node, reader text.Reader, pc parser.Context) {}
func (mathBlockParser) CanInterruptParagraph() bool                                { return true }
func (mathBlockParser) CanAcceptIndentedLine() bool                                { return false }

// mathFenceTransformer: a ```math fence is display math, as $$…$$ is
// (Transform: a goldmark parser.ASTTransformer).
type mathFenceTransformer struct{}

func (mathFenceTransformer) Transform(doc *ast.Document, reader text.Reader, pc parser.Context) {
	src := reader.Source()
	var fences []*ast.FencedCodeBlock
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if f, ok := n.(*ast.FencedCodeBlock); ok && entering && string(f.Language(src)) == "math" {
			fences = append(fences, f)
		}
		return ast.WalkContinue, nil
	})
	for _, f := range fences {
		m := &mathBlock{}
		m.SetLines(f.Lines())
		f.Parent().ReplaceChild(f.Parent(), f, m)
	}
}

func (r *zoneRenderer) mathInline(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		n := node.(*mathInline)
		class := "math math-inline"
		if n.Display {
			class = "math math-display"
		}
		w.WriteString(`<span class="` + class + `">`)
		w.Write(util.EscapeHTML(n.TeX))
		w.WriteString("</span>")
	}
	return ast.WalkSkipChildren, nil
}

func (r *zoneRenderer) mathBlock(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		w.WriteString(`<div class="math math-display">`)
		lines := node.Lines()
		for i := 0; i < lines.Len(); i++ {
			seg := lines.At(i)
			html.DefaultWriter.RawWrite(w, seg.Value(src))
		}
		w.WriteString("</div>\n")
	}
	return ast.WalkSkipChildren, nil
}

// inTableCell: whether n is in a table cell, where a "\|" is the cell's
// pipe (GFM), the "|" it stands for.
func inTableCell(n ast.Node) bool {
	for ; n != nil; n = n.Parent() {
		if n.Kind() == extast.KindTableCell {
			return true
		}
	}
	return false
}
