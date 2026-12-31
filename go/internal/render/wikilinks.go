// [[Wikilinks]]: their parser, their pipes in tables, and a link written
// with its label rendered.

package render

import (
	"bytes"
	gohtml "html"
	"regexp"
	"slices"
	"strings"
	"zonewiki/internal/mdtext"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Wikilinks ([[Page]], [[Page|Label]], [[Page#Section]], [[#Section]]) are
// an inline of their own, parsed where goldmark parses links, so code spans,
// math and raw HTML keep theirs as text. A table splits its rows at "|"
// before inlines are parsed: EscapeWikilinkPipes writes a wikilink's "|"
// as "\|" before the parse, GFM's pipe in a cell, and the parser reads it
// back.

var kindWikilink = ast.NewNodeKind("ZoneWikilink")

// wikilinkNode: [[Inner]]: a goldmark node (Kind, Dump).
type wikilinkNode struct {
	ast.BaseInline
	Inner string
}

func (n *wikilinkNode) Kind() ast.NodeKind         { return kindWikilink }
func (n *wikilinkNode) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

// wikilinkExtension adds wikilinkParser to a goldmark parser (Extend: a
// goldmark.Extender).
type wikilinkExtension struct{}

func (wikilinkExtension) Extend(m goldmark.Markdown) {
	// Before goldmark's links (200), which would take the [ as a link's.
	m.Parser().AddOptions(parser.WithInlineParsers(util.Prioritized(wikilinkParser{}, 190)))
}

// wikilinkParser reads a [[wikilink]], or ![[one]] (Trigger, Parse: a
// goldmark parser.InlineParser).
type wikilinkParser struct{}

func (wikilinkParser) Trigger() []byte { return []byte{'[', '!'} }

func (wikilinkParser) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	line, seg := block.PeekLine()
	if line[0] == '!' {
		if _, ok := wikilinkAt(line[1:]); !ok {
			return nil
		}
		// The ! is text (an image's would take the [).
		block.Advance(1)
		return ast.NewTextSegment(seg.WithStop(seg.Start + 1))
	}
	n, ok := wikilinkAt(line)
	if !ok {
		return nil
	}
	block.Advance(n)
	return &wikilinkNode{Inner: strings.ReplaceAll(string(line[2:n-2]), `\|`, "|")}
}

// wikilinkAt: the length of the [[…]] line starts with, as mdtext.WikilinkRE
// matches one (no bracket inside, on one line).
func wikilinkAt(line []byte) (int, bool) {
	if !bytes.HasPrefix(line, []byte("[[")) {
		return 0, false
	}
	end := bytes.Index(line[2:], []byte("]]"))
	if end <= 0 || bytes.ContainsAny(line[2:2+end], "[]\n") {
		return 0, false
	}
	return 2 + end + 2, true
}

// EscapeWikilinkPipes: text with the "|" of every wikilink in a table
// written "\\|", so the table doesn't split a cell at it (code masked: its
// text stays as it is). A table is a run of lines without a blank one that
// has a delimiter row (|---|:--:|); elsewhere a "\\|" would show.
func EscapeWikilinkPipes(text string) string {
	if !strings.Contains(text, "|") || !strings.Contains(text, "-") {
		return text
	}
	lines := strings.SplitAfter(text, "\n")
	for start := 0; start < len(lines); {
		end := start
		for end < len(lines) && strings.TrimSpace(lines[end]) != "" {
			end++
		}
		if slices.ContainsFunc(lines[start:end], func(l string) bool { return tableDelimRE.MatchString(strings.TrimRight(l, "\r\n")) }) {
			for i := start; i < end; i++ {
				lines[i] = mdtext.WikilinkRE.ReplaceAllStringFunc(lines[i], func(m string) string {
					return strings.ReplaceAll(m, "|", `\|`)
				})
			}
		}
		start = end + 1
	}
	return strings.Join(lines, "")
}

// tableDelimRE: a table's delimiter row, a "|" in it.
var tableDelimRE = regexp.MustCompile(`^ {0,3}\|?[ \t]*:?-+:?[ \t]*(?:\|[ \t]*:?-+:?[ \t]*)*\|?[ \t]*$`)

// wikilink writes a wikilink as Env.Wikilink makes it, its label rendered
// as a link's text is (emphasis, code, math), or as written without one.
func (r *zoneRenderer) wikilink(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*wikilinkNode)
	if r.env == nil || r.env.Wikilink == nil {
		_, _ = w.WriteString(gohtml.EscapeString("[[" + n.Inner + "]]"))
		return ast.WalkContinue, nil
	}
	open, label, close := r.env.Wikilink(n.Inner)
	_, _ = w.WriteString(open)
	_, _ = w.WriteString(renderLabel(label, r.env))
	_, _ = w.WriteString(close)
	return ast.WalkContinue, nil
}

// plainLabelRE: a label with nothing markdown or the typographer would
// change, written as it is (escaped) without a render.
var plainLabelRE = regexp.MustCompile("^[^*_\x60~$<>&\\\\'\"!\\[\\]]*$")

// renderLabel: a wikilink's label as inline markdown; its own HTML is text.
// env is the render's the label is in: its host, image policy and log.
func renderLabel(label string, env *Env) string {
	if plainLabelRE.MatchString(label) && !strings.Contains(label, "--") && !strings.Contains(label, "...") {
		return gohtml.EscapeString(label)
	}
	return Markdown(gohtml.EscapeString(label), &Env{Host: env.Host, HeadingIDs: HeadingNoID, LoadsFrom: env.LoadsFrom, Logf: env.Logf, escaped: true}, true)
}

// codeSpan: goldmark's code span; in an escaped source (Env.escaped) its
// text unescaped once, so [[P|`it's`]] shows it's, not &#39;.
func (r *zoneRenderer) codeSpan(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if r.env == nil || !r.env.escaped || !entering {
		return r.goldmark[ast.KindCodeSpan](w, src, node, entering)
	}
	_, _ = w.WriteString("<code>")
	for c := node.FirstChild(); c != nil; c = c.NextSibling() {
		v := bytes.ReplaceAll(c.(*ast.Text).Segment.Value(src), []byte("\n"), []byte(" "))
		quoteWriter{}.RawWrite(w, []byte(gohtml.UnescapeString(string(v))))
	}
	return ast.WalkSkipChildren, nil
}
