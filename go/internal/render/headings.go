// A heading's text, id, label in the side column and HTML, with its ✎ and
// ☑ N chip.

package render

import (
	"bytes"
	"fmt"
	gohtml "html"
	"strconv"
	"strings"
	"zonewiki/internal/mdtext"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/util"
)

// headingTitle: the heading's text, its code spans' too, not an image's alt.
func headingTitle(h ast.Node, src []byte) string {
	var b strings.Builder
	ast.Walk(h, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if n.Kind() == ast.KindImage {
			return ast.WalkSkipChildren, nil
		}
		b.WriteString(nodeWords(n, src))
		return ast.WalkContinue, nil
	})
	return b.String()
}

// nodeWords: the words a node says itself, as plain text, for a text made of
// the parsed nodes (headingTitle, plainWords): a text run's, its entities and
// escapes read but in code, a math span's TeX, a wikilink's label; "" for any
// other, whose words are its children's.
func nodeWords(n ast.Node, src []byte) string {
	switch n := n.(type) {
	case *ast.Text:
		v := n.Segment.Value(src)
		if !n.IsRaw() && n.Parent().Kind() != ast.KindCodeSpan {
			v = util.ResolveNumericReferences(util.ResolveEntityNames(util.UnescapePunctuations(v)))
		}
		return string(v)
	case *ast.String:
		// The typographer's quotes and dashes come as entities
		// (&rsquo;): the character, which the id then drops, as a
		// #Section link's id (mdtext.SectionAnchor) does.
		return string(util.ResolveEntityNames(n.Value))
	case *mathInline:
		return string(n.TeX)
	case *wikilinkNode:
		_, _, label := mdtext.SplitWikilink(n.Inner)
		return mdtext.PlainHeading(label)
	}
	return ""
}

// tocLabel: a heading's label for the side column, made from its parsed
// nodes, never from the rendered HTML: its text escaped, its code as
// <code>, its math as the article's math span (rendered in the browser),
// emphasis and strikethrough kept; links flattened to their text, a
// wikilink to its label as text, images and raw HTML left out. So nothing
// but Zonewiki's own few tags and escaped text is in it: cut out of the
// article (with its links taken out by a pattern), a heading's raw HTML
// came out joined anew ("<<a>form" a <form>, "src<a>doc=" an srcdoc)
// past defuseHTML.
//
//zone:complex 25
func tocLabel(h ast.Node, src []byte) string {
	var b strings.Builder
	write := func(v []byte) { b.WriteString(gohtml.EscapeString(string(v))) }
	_ = ast.Walk(h, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if n == h {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Image, *ast.RawHTML:
			return ast.WalkSkipChildren, nil
		case *ast.CodeSpan:
			if entering {
				b.WriteString("<code>")
				for c := n.FirstChild(); c != nil; c = c.NextSibling() {
					if t, ok := c.(*ast.Text); ok {
						write(bytes.ReplaceAll(t.Segment.Value(src), []byte("\n"), []byte(" ")))
					}
				}
				b.WriteString("</code>")
			}
			return ast.WalkSkipChildren, nil
		case *ast.Emphasis:
			tag := "em"
			if n.Level == 2 {
				tag = "strong"
			}
			if entering {
				b.WriteString("<" + tag + ">")
			} else {
				b.WriteString("</" + tag + ">")
			}
		case *extast.Strikethrough:
			if entering {
				b.WriteString("<del>")
			} else {
				b.WriteString("</del>")
			}
		case *ast.Text:
			if entering {
				write(util.ResolveNumericReferences(util.ResolveEntityNames(util.UnescapePunctuations(n.Segment.Value(src)))))
				if n.SoftLineBreak() || n.HardLineBreak() {
					b.WriteByte(' ')
				}
			}
		case *ast.String:
			if entering {
				// The typographer's quotes and dashes come as entities.
				write(util.ResolveEntityNames(n.Value))
			}
		case *ast.AutoLink:
			if entering {
				write(n.Label(src))
			}
			return ast.WalkSkipChildren, nil
		case *mathInline:
			if entering {
				class := "math math-inline"
				if n.Display {
					class = "math math-display"
				}
				b.WriteString(`<span class="` + class + `">`)
				write(n.TeX)
				b.WriteString("</span>")
			}
			return ast.WalkSkipChildren, nil
		case *wikilinkNode:
			if entering {
				_, _, label := mdtext.SplitWikilink(n.Inner)
				b.WriteString(gohtml.EscapeString(mdtext.PlainHeading(label)))
			}
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	return strings.TrimSpace(b.String())
}

// headingIDs: the ids a page's headings have so far. next: by heading, the
// number its next namesake tries first, as all before it are taken: counted
// from 1 each time, a page of many equal headings took a minute.
type headingIDs struct {
	taken map[string]bool
	next  map[string]int
}

func newHeadingIDs() headingIDs { return headingIDs{map[string]bool{}, map[string]int{}} }

// unique: a heading's id on the page (HeadingID), with -1, -2 … after it
// when one before has it already.
func (ids headingIDs) unique(slug string) string {
	u, i := HeadingID(slug), max(1, ids.next[slug])
	for ; ids.taken[u]; i++ {
		u = HeadingID(slug + "-" + strconv.Itoa(i))
	}
	ids.taken[u], ids.next[slug] = true, i
	return u
}

// heading: a section's heading on the page view sits in a section header
// with the ✎ that edits the section (numbered as PageSections cuts them),
// after its ☑ N chip when tasks link to it, which any ## or ### may have.
func (r *zoneRenderer) heading(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	n := node.(*ast.Heading)
	tag := fmt.Sprintf("h%d", n.Level)
	editable := r.env.EditSlug != "" && sectionHeading(n)
	if entering {
		if editable {
			fmt.Fprintf(w, `<div class="section-header section-header-%s">`, tag)
		}
		w.WriteString("<" + tag)
		if r.env.HeadingIDs == HeadingAsID {
			html.RenderAttributes(w, n, html.HeadingAttributeFilter)
		} else {
			id, hasID := n.AttributeString("id")
			for _, a := range n.Attributes() {
				if string(a.Name) != "id" && html.HeadingAttributeFilter.Contains(a.Name) {
					fmt.Fprintf(w, ` %s="%s"`, a.Name, util.EscapeHTML(attrBytes(a.Value)))
				}
			}
			if hasID && r.env.HeadingIDs == HeadingPID {
				fmt.Fprintf(w, ` data-pid="%s"`, util.EscapeHTML(attrBytes(id)))
			}
		}
		w.WriteString(">")
		return ast.WalkContinue, nil
	}
	w.WriteString("</" + tag + ">")
	if n.Level == 2 || n.Level == 3 {
		w.WriteString(r.env.SectionChips[attr(n, "id")])
	}
	if editable {
		r.sections++
		key := ""
		if r.sections <= len(r.env.SectionKeys) {
			key = "&amp;h=" + r.env.SectionKeys[r.sections-1]
		}
		fmt.Fprintf(w, `<a href="%s?section=%d%s" class="section-edit-btn" aria-label="Edit section" title="Edit section"></a></div>`,
			mdtext.PathURL("edit", r.env.EditSlug), r.sections, key)
	}
	w.WriteString("\n")
	return ast.WalkContinue, nil
}

// attrBytes: an attribute's value as goldmark keeps it ([]byte or string).
func attrBytes(v any) []byte {
	switch v := v.(type) {
	case []byte:
		return v
	case string:
		return []byte(v)
	}
	return []byte(fmt.Sprint(v))
}
