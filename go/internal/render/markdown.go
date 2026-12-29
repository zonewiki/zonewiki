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
// It knows no wiki: what a render needs of one (which hosts a page may load
// images from, where a problem is logged) is handed to it in Env, and the
// links to uploads are the wiki's to encode before (the web's
// Server.markdown). Of Zonewiki it imports only leaf packages
// (its row in layers, go/guards/layers_guard_test.go).

package render

import (
	"bufio"
	"bytes"
	"fmt"
	gohtml "html"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"zonewiki/internal/mdtext"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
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
	// frame (htmlFrame). nil: a link to it, as anywhere in a text.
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
	out := taskDates(buf.String(), env.Reader)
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

// urlRE: goldmark's linkify pattern, but the host needs no dot, so a bare
// http://localhost:5080 or http://nas:5080 in a self-hosted wiki is a link.
var urlRE = regexp.MustCompile(`^(?:http|https|ftp)://[-a-zA-Z0-9@:%._\+~#=]{1,256}(?:\.[a-z]+)?(?::\d+)?(?:[/#?][-a-zA-Z0-9@:%_+.~#$!?&/=\(\);,'">\^{}\[\]` + "`" + `]*)?`)

// LinkifiedURLs: the spans of the bare URLs in text (a page's, code
// masked) the render links (goldmark's linkify with urlRE): one with
// "http:", "https:" or "ftp:" not after an ASCII letter or digit nor an
// escaped byte (linkify
// takes one after a space, "*", "_", "~" or "(", and after any inline
// node, a typographer's quote too), ending where linkify ends it
// (punctuation trimmed, an unmatched ")" and an entity's "&…;" left out).
// More may be found (a URL in a link's text or in raw HTML, which the
// render leaves), never less.
func LinkifiedURLs(text string) [][2]int {
	var out [][2]int
	for i := 0; i < len(text); i++ {
		line := text[i:]
		if !strings.HasPrefix(line, "http:") && !strings.HasPrefix(line, "https:") && !strings.HasPrefix(line, "ftp:") {
			continue
		}
		if i > 0 && (asciiLetter(text[i-1]) || text[i-1] >= '0' && text[i-1] <= '9') ||
			(i-1-len(strings.TrimRight(text[:max(i-1, 0)], `\`)))%2 == 1 {
			continue // after a letter, a digit or an escaped byte: in a text run
		}
		if nl := strings.IndexByte(line, '\n'); nl >= 0 {
			line = line[:nl]
		}
		if m := urlRE.FindStringIndex(line); m != nil {
			end := linkifyEnd(line, m[1])
			out = append(out, [2]int{i, i + end})
			i += end - 1
		}
	}
	return out
}

// linkifyEnd: where linkify ends the URL urlRE matched in line up to m
// (goldmark's linkifyParser.Parse).
func linkifyEnd(line string, m int) int {
	i := m - 1
	for i > 0 && strings.IndexByte("?!.,:*_~", line[i]) >= 0 {
		i--
	}
	i++
	switch line[i-1] {
	case ')':
		i -= max(0, strings.Count(line[:i], ")")-strings.Count(line[:i], "("))
	case ';':
		j := i - 2
		for j >= 0 && (asciiLetter(line[j]) || line[j] >= '0' && line[j] <= '9') {
			j--
		}
		if j != i-2 && line[j] == '&' {
			i = j
		}
	}
	return i
}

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

// zoneTransformer, after parsing: checkboxes, heading ids, images, links
// (Transform: a goldmark parser.ASTTransformer).
type zoneTransformer struct {
	env *Env
}

var imgWidthRE = regexp.MustCompile(`\|(\d+)$`)

// cellImgWidthRE: imgWidthRE in a table cell, where the | is written \|.
var cellImgWidthRE = regexp.MustCompile(`\\?\|(\d+)$`)

// imageWidth: ![alt|300](url) is 300px wide, never wider than the text;
// the |300 comes off the alt.
func imageWidth(img *ast.Image, src []byte) {
	last, ok := img.LastChild().(*ast.Text)
	if !ok {
		return
	}
	re := imgWidthRE
	if inTableCell(img) {
		re = cellImgWidthRE
	}
	if m := re.FindSubmatchIndex(last.Segment.Value(src)); m != nil {
		width := string(last.Segment.Value(src)[m[2]:m[3]])
		last.Segment = last.Segment.WithStop(last.Segment.Start + m[0])
		img.SetAttributeString("style", "max-width:100%;width:"+width+"px")
		img.SetAttributeString("zone-width", width)
	}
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

// uploadLink: a link's or an image's target dest as Env.Uploads resolves
// it (a relative link to an upload of the page's own space, as its
// /uploads/… URL), or as written, which the Links then record too.
func (t *zoneTransformer) uploadLink(dest []byte) []byte {
	if t.env.Uploads == nil {
		return dest
	}
	if url, ok := t.env.Uploads(string(dest)); ok {
		return []byte(url)
	}
	return dest
}

// refused: a link's target as written, which Uploads left as it was
// (dest the same), is one Env.Refuses refuses.
func (t *zoneTransformer) refused(written, dest []byte) bool {
	return t.env.Refuses != nil && bytes.Equal(written, dest) && t.env.Refuses(string(dest))
}

// unsafeLink: a URL Zonewiki refuses to link (javascript:, vbscript:,
// data: but an image's). The page policy wouldn't run a script anyway.
func unsafeLink(href []byte) bool {
	h := strings.ToLower(strings.TrimSpace(string(href)))
	switch {
	case strings.HasPrefix(h, "javascript:"), strings.HasPrefix(h, "vbscript:"):
		return true
	case strings.HasPrefix(h, "data:"):
		for _, ok := range []string{"data:image/gif;", "data:image/png;", "data:image/jpeg;", "data:image/webp;"} {
			if strings.HasPrefix(h, ok) {
				return false
			}
		}
		return true
	}
	return false
}

// blockedImage: an image on another site the page policy won't load
// (pageCSP: only Zonewiki's own, and the external-content setting's hosts,
// Env.LoadsFrom). It is shown as a link to it, not as a broken image.
func (t *zoneTransformer) blockedImage(n *ast.Image) bool {
	host, ok := urlHost(string(n.Destination))
	return ok && !(t.env.Host != "" && strings.EqualFold(host, t.env.Host)) && !(t.env.LoadsFrom != nil && t.env.LoadsFrom(host))
}

// imageInstead: what puts another node in img's place where no <img> can
// show its target: a link to one the page may not load (blockedImage), an
// HTML file's frame or link (htmlFile); nil: it stays an image.
func (t *zoneTransformer) imageInstead(img *ast.Image, src []byte) func() {
	switch {
	case t.blockedImage(img):
		return func() { externalImage(img) }
	case isHTMLFile(img.Destination):
		return func() { t.htmlFile(img, src) }
	}
	return nil
}

// externalImage puts a link to img's target, an image the page may not
// load, in its place.
func externalImage(img *ast.Image) {
	link := ast.NewLink()
	link.Destination = img.Destination
	link.Title = []byte("An image on another site: not loaded (the external-content setting)")
	link.SetAttributeString("class", "external-image")
	link.SetAttributeString("target", "_blank")
	link.SetAttributeString("rel", "noopener noreferrer")
	for c := img.FirstChild(); c != nil; {
		next := c.NextSibling()
		link.AppendChild(link, c)
		c = next
	}
	if link.ChildCount() == 0 {
		link.AppendChild(link, ast.NewString(util.EscapeHTML(img.Destination)))
	}
	parent := img.Parent()
	parent.ReplaceChild(parent, img, link)
}

// urlHost: the host of an http(s) or scheme-less ("//host/…") URL; false
// for any other (a path of Zonewiki's own, data:).
func urlHost(href string) (string, bool) {
	rest, ok := strings.CutPrefix(href, "//")
	if !ok {
		scheme, after, _ := strings.Cut(href, ":")
		if !strings.EqualFold(scheme, "http") && !strings.EqualFold(scheme, "https") {
			return "", false
		}
		rest = strings.TrimLeft(after, "/")
	}
	host := rest
	for _, sep := range []string{"/", "?", "#", "\\"} {
		host, _, _ = strings.Cut(host, sep)
	}
	if i := strings.LastIndex(host, "@"); i >= 0 {
		host = host[i+1:]
	}
	return host, host != ""
}

// external: an http(s) link to another site opens in a new tab; one to the
// host the request came in on (Zonewiki itself) does not. Not url.Parse: it
// refuses some URLs a browser follows (a ` in the host, say).
func (t *zoneTransformer) external(n ast.Node, href []byte) {
	scheme, rest, _ := strings.Cut(string(href), ":")
	if !strings.EqualFold(scheme, "http") && !strings.EqualFold(scheme, "https") {
		return
	}
	host, _, _ := strings.Cut(strings.TrimPrefix(rest, "//"), "/")
	host, _, _ = strings.Cut(host, "?")
	host, _, _ = strings.Cut(host, "#")
	if t.env.Host != "" && strings.EqualFold(host, t.env.Host) {
		return
	}
	n.SetAttributeString("target", "_blank")
	n.SetAttributeString("rel", "noopener noreferrer")
}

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

// uniqueSlug: a heading's id on the page (HeadingID), with -1, -2 … after
// it when one before has it already.
func uniqueSlug(slug string, seen map[string]bool) string {
	u := HeadingID(slug)
	for i := 1; seen[u]; i++ {
		u = HeadingID(fmt.Sprintf("%s-%d", slug, i))
	}
	seen[u] = true
	return u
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

// defusedTagRE: the start of a tag that makes a form or submits one, or
// that changes what the page is (a refresh to elsewhere, a base for its
// links), or that has the browser look another host up (<link
// rel=dns-prefetch>, which no policy stops: the name asked for can carry
// what the page's writer wants sent). A page's raw HTML is rendered as
// written, but these would work as Zonewiki's own: script-src keeps a page's scripts from running and
// form-action keeps its forms from posting elsewhere, but a form posting to
// Zonewiki itself (<form method=post action="/delete/…">, a <button
// formaction=…> or <button form=…> using one of Zonewiki's own forms) is
// same-origin, so the Origin check lets it through, and one click on a page
// another user (or an assistant that read a prompt injection) wrote would
// delete or overwrite the viewer's pages. And a <script>: none in a page
// runs (script-src), but a <script type="application/json"> is data Zonewiki's
// own scripts may read (the task lists' tasks, taskData), so a page makes
// none, and a script element in a page is always Zonewiki's. And SVG's
// SMIL elements (<set>, <animate>, <animateMotion>, <animateTransform>):
// they can set an href (attributeName="href" to="…") that no href
// attribute spells, so the refused-href scan can't read it; their
// animation is lost. Their "<" is escaped, so they show as text.
var defusedTagRE = regexp.MustCompile(`(?i)<(/?(?:form|input|button|select|textarea|option|optgroup|datalist|fieldset|keygen|isindex|meta|base|link|script|set|animate|animatemotion|animatetransform)(?:[\s/>]|$))`)

// htmlTagRE: a start tag, its quoted values whole (a ">" in one doesn't
// end it), for wikilinksInHTML. srcdocRE: a srcdoc attribute with a value.
// An iframe's srcdoc is a document of its own with the page's origin and
// policy, written with entities (&lt;form …), which defusedTagRE can't see:
// it is renamed, so the frame is empty. Wherever "srcdoc" is followed by
// "=" (HTML's whitespace between them or not), not only inside what looks
// like a tag: a browser's reading of where a tag ends differs from any
// pattern's (<iframe a=b' srcdoc="…">: the quote is part of a's value, no
// string's start), so no pattern decides it; and where the raw HTML ends
// right after the name, as what is rendered next may start with the "="
// (a list item's text after <pre></pre><iframe srcdoc). The word in a
// sentence stays.
//
// pingRE: a link's ping attribute with a value, likewise wherever it is
// followed by "=", but only as a name of its own (not "mapping=",
// "data-ping="): a followed link posts to each URL in it, same-origin and
// with the viewer's cookie, so <a ping="/delete/plans"> would delete a
// page with the click that reads on (the request checks refuse a ping
// too: notPing).
//
// lazyRE: a loading attribute: whether a lazy frame loads hangs on what the
// page's style makes of the reader's view, and an HTML file in it can tell
// another host that it did (HTML files in docs/spec/security.md).
//
// attributionRE: an attributionsrc attribute (attribution reporting), on
// any element: a browser that has it asks each URL in it as the page
// shows (a link's: with the click), with the viewer's cookie, and the
// request says it is a script's fetch, so the request checks let it
// through (partOfPage in go/internal/web). With no value it is the
// element's own src that is asked, so no "=" is looked for, and what
// follows isn't matched: it may be the space before a second one, the one
// the browser would take once the first is renamed. The word in a raw HTML block's sentence, or in an
// address in raw HTML, is renamed too.
//
// idRE: an id or name attribute's value, wherever "id" or "name" is a name
// of its own followed by "=" (after what can end an attribute before it:
// HTML's whitespace, "/", a quote; not "?id=" in a URL, "data-id="). A
// page's element must not stand in for one of Zonewiki's, which its scripts
// find by id (getElementById: a <data id="task-edit-id" value=…> ahead of
// the task dialog's field would aim its save at another task) and the
// browser by name (window.x, document.x). So the value gets
// "user-content-" in front, as GitHub's do; a #link to it finds it all the
// same (js/util.js hashTarget). idEndRE: such a name where the raw HTML
// ends, renamed (what is rendered next may start with its "=").
//
// What in a page names one of its elements by id follows it there, so it
// finds the page's own and never one of Zonewiki's (fragRefs): a label's
// for (idRE takes it with the ids: a <label for="task-add-btn"> laid over
// the page clicked Zonewiki's button with the reader's every click), and
// the fragment of every href, xlink:href and url() (an SVG <use>, a
// gradient's template, fill, clip-path, marker-*, a link), read from
// each of hrefNameRE's and urlRefRE's matches.
var (
	htmlTagRE     = regexp.MustCompile(`<[A-Za-z](?:[^>"']|"[^"]*"|'[^']*')*`)
	srcdocRE      = regexp.MustCompile(`(?i)srcdoc([\t\n\f\r ]*(?:=|$))`)
	pingRE        = regexp.MustCompile(`(?i)(^|[^A-Za-z0-9_-])(ping[\t\n\f\r ]*(?:=|$))`)
	attributionRE = regexp.MustCompile(`(?i)(^|[^A-Za-z0-9_-])(attributionsrc)`)
	lazyRE        = regexp.MustCompile(`(?i)(^|[\t\n\f\r /"'])(loading[\t\n\f\r ]*(?:=|$))`)
	idRE          = regexp.MustCompile(`(?i)(^|[\t\n\f\r /"'])((?:id|name|for)[\t\n\f\r ]*=[\t\n\f\r ]*["']?)`)
	idEndRE       = regexp.MustCompile(`(?i)(^|[\t\n\f\r /"'])((?:id|name|for)[\t\n\f\r ]*)$`)
	urlRefRE      = regexp.MustCompile(`(?i)url\(`)
	hrefNameRE    = regexp.MustCompile(`(?i)(?:^|[\t\n\f\r /"'])((?:xlink:)?href)`)
)

// tagEnd: ends any tag before it, whatever quoted value it is open in, and
// is a comment where none is. Raw HTML may leave a tag open, and what is
// rendered next may be text with no tag before it (a tight list's item
// after <pre></pre><iframe): a browser read the text as the open tag's
// attributes, which no rule of defuseHTML had seen.
//
// wholeTagsRE: raw HTML that needs none: each "<" in it starts a comment or
// a tag written so plainly (no "<" or ">" in it, each value quoted or
// without quotes and "=") that a browser ends it at its ">", whatever came
// before.
const tagEnd = `<!--"'>-->`

var wholeTagsRE = regexp.MustCompile(`^(?:[^<]|<!--[^<>]*-->|</?[A-Za-z][A-Za-z0-9-]*(?:\s+[A-Za-z_:@][A-Za-z0-9_:.@-]*(?:\s*=\s*(?:"[^"<>]*"|'[^'<>]*'|[^\s"'=<>` + "`" + `]+))?)*\s*/?>)*$`)

// endTags: raw, with tagEnd after it unless its tags are plainly whole.
func endTags(raw []byte) []byte {
	if wholeTagsRE.Match(raw) {
		return raw
	}
	return append(raw, tagEnd...)
}

// styleTagRE: a <style>'s start or end, for Env.NoStyle.
var styleTagRE = regexp.MustCompile(`(?i)<(/?style(?:[\s/>]|$))`)

// defuse: defuseHTML, and a <style> as text where the render says so.
func (r *zoneRenderer) defuse(raw []byte) []byte {
	raw = defuseHTML(raw)
	if r.env != nil && r.env.NoStyle {
		raw = styleTagRE.ReplaceAll(raw, []byte("&lt;$1"))
	}
	return raw
}

// defuseHTML: raw HTML with defusedTagRE's tags as text, no srcdoc,
// ping, attributionsrc or loading (lazyRE), and its ids and names its own (user-content-…), what names them
// too.
func defuseHTML(raw []byte) []byte {
	raw = srcdocRE.ReplaceAll(raw, []byte("data-defused-srcdoc$1"))
	raw = pingRE.ReplaceAll(raw, []byte("${1}data-defused-$2"))
	raw = attributionRE.ReplaceAll(raw, []byte("${1}data-defused-$2"))
	raw = lazyRE.ReplaceAll(raw, []byte("${1}data-defused-$2"))
	raw = idRE.ReplaceAll(raw, []byte("${1}${2}user-content-"))
	raw = idEndRE.ReplaceAll(raw, []byte("${1}data-defused-$2"))
	raw = fragRefs(raw)
	return defusedTagRE.ReplaceAll(raw, []byte("&lt;$1"))
}

// rawHTML: inline raw HTML, as goldmark's unsafe renderer writes it, its
// relative upload links resolved (uploadAttrs), then defused, its tags ended
// (endTags).
func (r *zoneRenderer) rawHTML(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		segs := node.(*ast.RawHTML).Segments
		var raw []byte
		for i := 0; i < segs.Len(); i++ {
			seg := segs.At(i)
			raw = append(raw, seg.Value(source)...)
		}
		_, _ = w.Write(endTags(r.defuse(r.uploadAttrs(raw))))
	}
	return ast.WalkSkipChildren, nil
}

// htmlBlock: an HTML block, as goldmark's unsafe renderer writes it, its
// relative upload links resolved (uploadAttrs), then defused as a whole (a
// tag may span its lines), its tags ended (endTags).
func (r *zoneRenderer) htmlBlock(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.HTMLBlock)
	var raw []byte
	for i := 0; i < n.Lines().Len(); i++ {
		line := n.Lines().At(i)
		raw = append(raw, line.Value(source)...)
	}
	if n.HasClosure() {
		raw = append(raw, n.ClosureLine.Value(source)...)
	}
	_, _ = w.Write(endTags(r.wikilinksInHTML(r.defuse(r.uploadAttrs(raw)))))
	return ast.WalkContinue, nil
}

// wikilinksInHTML: an HTML block's wikilinks as links, in its text between
// the tags (goldmark parses no inlines in it), not in a tag's attributes.
func (r *zoneRenderer) wikilinksInHTML(raw []byte) []byte {
	if r.env == nil || r.env.Wikilink == nil || !bytes.Contains(raw, []byte("[[")) {
		return raw
	}
	var out []byte
	last := 0
	link := func(text []byte) []byte {
		return mdtext.WikilinkRE.ReplaceAllFunc(text, func(m []byte) []byte {
			if bytes.ContainsAny(m, "\n") {
				return m
			}
			open, label, close := r.env.Wikilink(string(m[2 : len(m)-2]))
			return []byte(open + renderLabel(label, r.env) + close)
		})
	}
	for _, tag := range htmlTagRE.FindAllIndex(raw, -1) {
		out = append(out, link(raw[last:tag[0]])...)
		out = append(out, raw[tag[0]:tag[1]]...)
		last = tag[1]
	}
	return append(out, link(raw[last:])...)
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
