// A page's raw HTML as it is written out: defused, so it can't act as
// Zonewiki's own, its tags ended, and an HTML block's wikilinks made links.

package render

import (
	"bytes"
	"regexp"
	"zonewiki/internal/mdtext"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/util"
)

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
