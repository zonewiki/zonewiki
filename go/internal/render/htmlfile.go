// An uploaded HTML file on a page: ![label|1920](_assets/report.html) alone
// in its paragraph is the file in a frame, with what opens it larger and
// what downloads it; anywhere else a link to it. What the file may do in
// the frame is said by its own response (htmlCSP in go/internal/web).

package render

import (
	"net/url"
	"path"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/util"
	"zonewiki/internal/mdtext"
)

// htmlFrame: an uploaded HTML file shown in a frame, a block.
type htmlFrame struct {
	ast.BaseBlock
	label, src, view, width string // width: "" or how wide the file is laid out, in px
}

var kindHTMLFrame = ast.NewNodeKind("ZoneHTMLFrame")

func (n *htmlFrame) Kind() ast.NodeKind         { return kindHTMLFrame }
func (n *htmlFrame) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

// isHTMLFile: an image's target names an HTML file of the wiki's, which no
// <img> shows. An address no link may have (unsafeLink) is none.
func isHTMLFile(dest []byte) bool {
	if _, elsewhere := urlHost(string(dest)); elsewhere || unsafeLink(dest) {
		return false
	}
	return mdtext.IsHTMLFile(targetPath(string(dest)))
}

// targetPath: a link's target without its query and fragment.
func targetPath(href string) string {
	if i := strings.IndexAny(href, "?#"); i >= 0 {
		return href[:i]
	}
	return href
}

// htmlFile puts in img's place, an image whose target is an HTML file, the
// file's frame where it stands alone in its paragraph and Env.FileView
// knows it, else a link to it (the label alone in a link, whose own target
// stays).
func (t *zoneTransformer) htmlFile(img *ast.Image, src []byte) {
	var words strings.Builder
	_ = ast.Walk(img, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			words.WriteString(nodeWords(n, src))
		}
		return ast.WalkContinue, nil
	})
	label := strings.TrimSpace(words.String())
	if label == "" {
		label = path.Base(targetPath(string(img.Destination)))
		if name, err := url.PathUnescape(label); err == nil {
			label = name
		}
	}
	parent := img.Parent()
	if p, alone := parent.(*ast.Paragraph); alone && p.ChildCount() == 1 && t.env.FileView != nil {
		if view, ok := t.env.FileView(string(img.Destination)); ok {
			frame := &htmlFrame{label: label, src: string(img.Destination), view: view}
			if w, ok := img.AttributeString("zone-width"); ok {
				frame.width = w.(string)
			}
			p.Parent().ReplaceChild(p.Parent(), p, frame)
			return
		}
	}
	text := ast.NewString(util.EscapeHTML([]byte(label)))
	for n := parent; n != nil; n = n.Parent() {
		if n.Kind() == ast.KindLink {
			parent.ReplaceChild(parent, img, text)
			return
		}
	}
	link := ast.NewLink()
	link.Destination = img.Destination
	link.AppendChild(link, text)
	parent.ReplaceChild(parent, img, link)
}

// htmlFrame writes the frame, its scripts off: they run in its view alone
// (htmlPolicy in go/internal/web). sandbox and no referrer here too, though
// the file's own policy seals it, so whatever else answers at its address
// (a sign-in page) runs with no more. Not lazy (lazyRE). js/htmlfile.js scales it to its width.
func (r *zoneRenderer) htmlFrame(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*htmlFrame)
	attr := func(s string) string { return strings.ReplaceAll(string(util.EscapeHTML([]byte(s))), "'", "&#39;") }
	href := func(s string) string { return attr(string(util.URLEscape([]byte(s), true))) }
	label, src := attr(n.label), href(n.src)
	width := ""
	if n.width != "" {
		width = ` data-width="` + n.width + `"`
	}
	open := ""
	if n.view != "" {
		open = `<a href="` + href(n.view) + `" title="By itself, its scripts running">Open</a>`
	}
	_, _ = w.WriteString(`<figure class="html-file"` + width + `><div class="html-file-box"><iframe src="` + src + `" title="` + label +
		`" sandbox referrerpolicy="no-referrer"></iframe></div>` +
		`<figcaption><span class="html-file-name">` + label + `</span>` +
		open + `<a href="` + src + `" download>Download</a></figcaption></figure>` + "\n")
	return ast.WalkSkipChildren, nil
}
