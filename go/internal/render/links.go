// A page's links and images: the bare URLs that are linked, an image's
// width, uploads' addresses, the links refused as unsafe, images on another
// site the page may not load, and external links in a new tab.

package render

import (
	"bytes"
	"regexp"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/util"
)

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
