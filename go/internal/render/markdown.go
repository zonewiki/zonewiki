// Zonewiki's markdown to HTML, on goldmark: goldmark's own
// output where Zonewiki doesn't care (footnotes, deflists, entities, URL
// escaping), Zonewiki's rules where a feature depends on them: checkboxes
// the page can tick (counted as mdtext counts them), callouts, heading ids
// that [[Page#Section]] points at, ✎ and ☑ N per section, image width and
// img-block, external links in a new tab, task-date chips, math (math.go).
// docs/spec/rendering.md has the differences. And a page's headings,
// sections (sections.go) and checkboxes (checkboxes.go) as the same parser
// finds them, and the ids a heading may take (elementids.go).
//
// Here is a render's frame: Env, Markdown, the goldmark set up with the
// rules, its quote writer, and the walk over the parsed text
// (zoneTransformer). Callouts, task boxes and date chips are blocks.go's,
// links and images links.go's, headings headings.go's, raw HTML
// rawhtml.go's, @names mentions.go's and [[links]] wikilinks.go's.
//
// It knows no wiki: what a render needs of one (which hosts a page may load
// images from, where a problem is logged) is handed to it in Env, and the
// links to uploads are the wiki's to encode before (the web's
// Server.markdown). Of Zonewiki it imports only leaf packages
// (its row in layers, go/guards/layers_guard_test.go).

package render

import (
	"bufio"
	"bytes"
	"strings"
	"sync"
	"zonewiki/internal/mdtext"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Env is what a render needs besides the text: the page being viewed
// (EditSlug: ✎ per section), the ☑ N chips by heading id, and the
// request's Host (links to it are not external).
type Env struct {
	EditSlug     string            // the page whose sections get ✎ links; "": none
	SectionKeys  []string          // a key per section, for its ✎ link (SectionKeys)
	SectionChips map[string]string // the ☑ N chip's HTML after a heading, by its id
	Host         string            // the request's Host: a link to it isn't external
	HeadingIDs   HeadingIDs        // what a heading's id becomes
	// Wikilink: a [[link]]'s HTML around its label, inner what is between
	// the brackets; nil: wikilinks stay text.
	Wikilink func(inner string) (open, label, close string)
	// LineBreaks: a line's end inside a paragraph is a line break (a task's
	// comment); without it lines in a row join, as on a page.
	LineBreaks bool
	// TOC: where the render puts the ## and ### headings it parses, for
	// the side column's "On this page" (railToc); nil: nowhere.
	TOC *[]TOCEntry
	// Links: where the render puts the targets of the links, images and
	// autolinks it parses, in the page's order, for the page's Files
	// (pageFiles); nil: nowhere.
	Links *[]string
	// Uploads: the URL of an upload a relative link in the text names,
	// resolved from the page whose text it is; ok false: not an upload
	// link, left as written. nil: no page, every link left as written. It is
	// asked of every target, so a task's text may have an address in its place
	// (the web's taskUploadLinks).
	Uploads func(href string) (url string, ok bool)
	// FileView: the address of the view that shows the uploaded HTML file at
	// an image's target by itself (the web's /view); ok false: no upload.
	// ![label](report.html) alone in its paragraph is then the file in a
	// frame (htmlFrame), without its Open where view is "" (strangers have
	// no such view). nil: a link to it, as anywhere in a text.
	FileView func(href string) (view string, ok bool)
	// Refuses: whether a link's href, one Uploads left as written, is one
	// the browser reads as a page's that the text may not name (a
	// relative one climbing out of its space): the link is its text
	// alone, as an unsafe link's, and not in Links. nil: none refused.
	Refuses func(href string) bool
	// Mention: whether @name is shown as a chip: the name of a user who is
	// told by it (MentionChips in go/internal/news/mentions.go), and whether that is the
	// reader themselves; nil: a name stays text.
	Mention func(name string) (chip, me bool)
	// NoStyle: a <style> in the raw HTML shows as text (a task's notes and
	// comments, renderNotes: they go with the task onto every page that
	// shows its list, the reader's own among them, where a <style> would
	// restyle Zonewiki's own controls).
	NoStyle bool
	// LoadsFrom: whether the page may load an image from host (a URL's,
	// maybe with a port), as the wiki's external-content setting says now;
	// asked for each image on another site the render meets
	// (blockedImage). nil: from no other host.
	LoadsFrom func(host string) bool
	// Logf: where a render's problem is told, as Zonewiki's log writes a
	// line; nil: nowhere.
	Logf func(format string, args ...any)
	// Reader: the name of who reads the render; a tick's chip names who
	// ticked the box only where that was someone else (taskDates). "": no
	// one signed in, so every name shows.
	Reader string
	// NoDates: a tick's comment stays one, unseen, and becomes no date chip,
	// which names who ticked the box (taskDates): for strangers.
	NoDates bool
	// escaped: the source is HTML-escaped text (a wikilink's label,
	// renderLabel), so a code span shows its text unescaped once: as
	// typed, not its entities (codeSpan).
	escaped bool
}

// TOCEntry: a ## or ### heading as the side column lists it: its level,
// its id, and its label as HTML made from the parsed heading (tocLabel).
type TOCEntry struct {
	Level int
	ID    string
	Label string
}

// HeadingIDs: how headings carry their ids: as id (a page), as data-pid
// (the search modal's preview, over a page with its own ids), or not at
// all (task notes and comments, inside a page).
type HeadingIDs int

const (
	HeadingAsID HeadingIDs = iota // as id: a page
	HeadingPID                    // as data-pid: the search modal's preview
	HeadingNoID                   // none: task notes and comments
)

// typographer: curly quotes, dashes and the ellipsis; not « » for << >>.
var typographer = extension.NewTypographer(extension.WithTypographicSubstitutions(
	extension.TypographicSubstitutions{extension.LeftAngleQuote: []byte("&lt;&lt;"), extension.RightAngleQuote: []byte("&gt;&gt;")}))

// Markdown renders src; inline renders it as one paragraph's inline
// content (no headings, lists, quotes …). Where Env.Refuses is set, the
// whole of what it renders, as the browser gets it, is read once for the
// hrefs to blank (dropRefusedHrefs): a tag raw HTML leaves open may take
// in the markdown text after it.
func Markdown(src string, env *Env, inline bool) string {
	pool := &blockRenderers
	if inline {
		pool = &inlineRenderers
	}
	m := pool.Get().(*mdRenderer)
	defer pool.Put(m)
	m.renderer.sections = 0
	m.renderer.env, m.transformer.env = env, env
	var buf bytes.Buffer
	if err := m.md.Convert([]byte(src), &buf); err != nil && env.Logf != nil {
		env.Logf("markdown: %v", err)
	}
	m.renderer.env, m.transformer.env = nil, nil
	// Escaped text never holds a "<!--", so only raw HTML's comments match.
	out := buf.String()
	if !env.NoDates {
		out = taskDates(out, env.Reader)
	}
	if inline {
		out = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(out), "<p>"), "</p>")
	}
	if env.Refuses != nil {
		out = string(dropRefusedHrefs([]byte(out), env.Refuses))
	}
	return out
}

// mdRenderer: a goldmark set up with Zonewiki's rules, built once and reused
// (a sync.Pool each for block and inline rendering): its transformer and
// renderer are bound to one render's Env at a time, and the renderer
// counts the sections it has numbered, so a render has one to itself.
type mdRenderer struct {
	md          goldmark.Markdown
	transformer *zoneTransformer
	renderer    *zoneRenderer
}

var (
	blockRenderers  = sync.Pool{New: func() any { return newMDRenderer(false) }}
	inlineRenderers = sync.Pool{New: func() any { return newMDRenderer(true) }}
)

// quoteWriter: goldmark's writer (html.DefaultWriter), its "'" written
// as &#39;, as it writes a '"' as &quot;: in text, code spans, code
// blocks, titles and math (in URLs: quotedURL). So an href=' … in the
// render is the writer's raw HTML alone, never a quote the text shows,
// which would open a value running to the render's end for the
// refused-href scan (dropRefusedHrefs), taking the rest of the render
// with it.
type quoteWriter struct{}

func (quoteWriter) Write(w util.BufWriter, src []byte) {
	html.DefaultWriter.Write(quoteEscaper{w}, src)
}

func (quoteWriter) RawWrite(w util.BufWriter, src []byte) {
	html.DefaultWriter.RawWrite(quoteEscaper{w}, src)
}

func (quoteWriter) SecureWrite(w util.BufWriter, src []byte) {
	html.DefaultWriter.SecureWrite(quoteEscaper{w}, src)
}

// quoteEscaper: w, with each "'" written to it as &#39;.
type quoteEscaper struct{ util.BufWriter }

func (q quoteEscaper) Write(b []byte) (int, error) {
	n := len(b)
	for len(b) > 0 {
		i := bytes.IndexByte(b, '\'')
		if i < 0 {
			_, err := q.BufWriter.Write(b)
			return n, err
		}
		if _, err := q.BufWriter.Write(b[:i]); err != nil {
			return 0, err
		}
		if _, err := q.BufWriter.WriteString("&#39;"); err != nil {
			return 0, err
		}
		b = b[i+1:]
	}
	return n, nil
}

func (q quoteEscaper) WriteString(s string) (int, error) {
	if _, err := q.Write([]byte(s)); err != nil {
		return 0, err
	}
	return len(s), nil
}

func (q quoteEscaper) WriteByte(c byte) error {
	_, err := q.Write([]byte{c})
	return err
}

func (q quoteEscaper) WriteRune(r rune) (int, error) {
	return q.WriteString(string(r))
}

func newMDRenderer(inline bool) *mdRenderer {
	m := &mdRenderer{transformer: &zoneTransformer{}, renderer: &zoneRenderer{goldmark: funcsByKind{}}}
	// goldmark's renderers, with the options of WithRendererOptions below.
	html.NewRenderer(html.WithUnsafe(), html.WithXHTML(), html.WithWriter(quoteWriter{})).RegisterFuncs(m.renderer.goldmark)
	opts := []goldmark.Option{
		goldmark.WithExtensions(extension.Table, extension.Strikethrough,
			extension.NewLinkify(extension.WithLinkifyURLRegexp(urlRE)),
			extension.Footnote, extension.DefinitionList, typographer, mathExtension{block: !inline}, wikilinkExtension{}, mentionExtension{}),
		goldmark.WithParserOptions(
			parser.WithParagraphTransformers(
				util.Prioritized(alertTransformer{}, 100),
				util.Prioritized(taskTransformer{}, 200),
			),
			parser.WithASTTransformers(util.Prioritized(m.transformer, 1000)),
		),
		goldmark.WithRendererOptions(
			html.WithUnsafe(), html.WithXHTML(), html.WithWriter(quoteWriter{}),
			renderer.WithNodeRenderers(util.Prioritized(m.renderer, 100)),
		),
	}
	if inline {
		opts = append([]goldmark.Option{goldmark.WithParser(parser.NewParser(
			parser.WithBlockParsers(util.Prioritized(parser.NewParagraphParser(), 1000)),
			parser.WithInlineParsers(parser.DefaultInlineParsers()...),
			parser.WithParagraphTransformers(parser.DefaultParagraphTransformers()...),
		))}, opts...)
	}
	m.md = goldmark.New(opts...)
	return m
}

// zoneTransformer, after parsing: checkboxes, heading ids, images, links
// (Transform: a goldmark parser.ASTTransformer).
type zoneTransformer struct {
	env *Env
}

//zone:complex 30
func (t *zoneTransformer) Transform(doc *ast.Document, reader text.Reader, pc parser.Context) {
	src := reader.Source()
	slugs := map[string]bool{}
	var unsafe []ast.Node
	var instead []func() // what images give way to (imageInstead), once all is walked
	defer func() {
		for _, put := range instead {
			put()
		}
	}()
	defer func() {
		// Such a link is its text.
		for _, n := range unsafe {
			parent := n.Parent()
			for c := n.FirstChild(); c != nil; {
				next := c.NextSibling()
				parent.InsertBefore(parent, n, c)
				c = next
			}
			parent.RemoveChild(parent, n)
		}
	}()
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.ListItem:
			if at, ok := n.AttributeString("zone-task"); ok {
				mark := at.(int)
				n.RemoveAttributes()
				n.SetAttributeString("class", "task-list-item")
				p := n.FirstChild()
				p.InsertBefore(p, p.FirstChild(), &checkbox{Checked: src[mark] != ' ', Mark: mark})
			}
		case *ast.Paragraph:
			// An image alone in its paragraph may grow beyond the text width.
			if img, ok := n.FirstChild().(*ast.Image); ok && n.ChildCount() == 1 && t.imageInstead(img, src) == nil {
				n.SetAttributeString("class", "img-block")
			}
		case *ast.Image:
			n.Destination = t.uploadLink(n.Destination)
			if t.env.Links != nil && !t.blockedImage(n) {
				*t.env.Links = append(*t.env.Links, string(n.Destination))
			}
			imageWidth(n, src)
			if put := t.imageInstead(n, src); put != nil {
				instead = append(instead, put)
			}
		case *ast.Link:
			written := n.Destination
			n.Destination = t.uploadLink(written)
			if unsafeLink(n.Destination) || t.refused(written, n.Destination) {
				unsafe = append(unsafe, n)
			} else if t.env.Links != nil {
				*t.env.Links = append(*t.env.Links, string(n.Destination))
			}
			t.external(n, n.Destination)
		case *ast.AutoLink:
			if unsafeLink(n.URL(src)) {
				// Its text as its child, kept as an unsafe link's are.
				n.AppendChild(n, ast.NewString(n.Label(src)))
				unsafe = append(unsafe, n)
				return ast.WalkContinue, nil
			}
			if t.env.Links != nil {
				*t.env.Links = append(*t.env.Links, string(n.URL(src)))
			}
			t.external(n, n.URL(src))
		case *ast.Heading:
			if n.Level <= 3 {
				id := uniqueSlug(mdtext.HeadingID(headingTitle(n, src)), slugs)
				n.SetAttributeString("id", id)
				if t.env.TOC != nil && n.Level >= 2 {
					*t.env.TOC = append(*t.env.TOC, TOCEntry{n.Level, id, tocLabel(n, src)})
				}
			}
		case *ast.Text:
			if t.env.LineBreaks && n.SoftLineBreak() {
				n.SetHardLineBreak(true)
			}
		}
		return ast.WalkContinue, nil
	})
}

// zoneRenderer: headings (✎, ☑ N), callouts, checkboxes, a page's raw
// HTML (defuseHTML); goldmark's renderers do the rest. RegisterFuncs:
// a goldmark renderer.NodeRenderer.
type zoneRenderer struct {
	env      *Env
	sections int
	goldmark funcsByKind // goldmark's own renderers, as newMDRenderer sets them up
}

func (r *zoneRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindHeading, r.heading)
	reg.Register(ast.KindRawHTML, r.rawHTML)
	reg.Register(ast.KindHTMLBlock, r.htmlBlock)
	reg.Register(ast.KindBlockquote, r.blockquote)
	reg.Register(kindCheckbox, r.checkbox)
	reg.Register(kindMathInline, r.mathInline)
	reg.Register(kindMathBlock, r.mathBlock)
	reg.Register(kindWikilink, r.wikilink)
	reg.Register(kindMention, r.mention)
	reg.Register(kindHTMLFrame, r.htmlFrame)
	reg.Register(ast.KindCodeSpan, r.codeSpan)
	for _, k := range []ast.NodeKind{ast.KindLink, ast.KindImage, ast.KindAutoLink} {
		reg.Register(k, quotedURL(r.goldmark[k]))
	}
}

// funcsByKind: a renderer.NodeRendererFuncRegisterer that keeps what is
// registered.
type funcsByKind map[ast.NodeKind]renderer.NodeRendererFunc

func (f funcsByKind) Register(k ast.NodeKind, fn renderer.NodeRendererFunc) { f[k] = fn }

// quotedURL: base, the renderer of a link, an image or an autolink, with
// each "'" in the tag it writes (the URL; quoteWriter writes a title's
// and an alt's as &#39;) as %27, and in the text after it (an
// autolink's) as &#39;. The browser reads the same URL and text, and the
// refused-href scan (dropRefusedHrefs) no quote opening a value that
// runs to the render's end, taking the rest of the render with it.
func quotedURL(base renderer.NodeRendererFunc) renderer.NodeRendererFunc {
	return func(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		var url, label []byte
		switch n := node.(type) {
		case *ast.Link:
			url = n.Destination
		case *ast.Image:
			url = n.Destination
		case *ast.AutoLink:
			url, label = n.URL(src), n.Label(src)
		}
		if !entering || !bytes.ContainsRune(url, '\'') && !bytes.ContainsRune(label, '\'') {
			return base(w, src, node, entering)
		}
		var b bytes.Buffer
		bw := bufio.NewWriter(&b)
		status, err := base(bw, src, node, entering)
		_ = bw.Flush()
		out := b.Bytes()
		tag := bytes.IndexByte(out, '>') + 1
		_, _ = w.Write(bytes.ReplaceAll(out[:tag], []byte("'"), []byte("%27")))
		_, _ = w.Write(bytes.ReplaceAll(out[tag:], []byte("'"), []byte("&#39;")))
		return status, err
	}
}

func attr(n ast.Node, name string) string {
	v, _ := n.AttributeString(name)
	s, _ := v.(string)
	return s
}
