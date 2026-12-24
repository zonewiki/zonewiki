// Raw HTML's relative upload links (Env.Uploads). Raw HTML is not in
// goldmark's tree: rawHTML and htmlBlock write its bytes, so the links in
// its tags' src, href, poster and srcset are found in the bytes, as a
// browser's tokenizer reads them (tags, quoted and unquoted values,
// comments, the elements whose text holds no tags), their values decoded
// as a browser decodes an attribute's character references.
//
// Each chunk of raw HTML (an inline tag, an HTML block) is read alone,
// from the tokenizer's first state, while the browser goes on from the
// chunk before: after a block left open in an attribute's value or a
// comment, or inline <xmp> … </xmp>, a link the browser reads as text may
// be resolved. That is safe because defuseHTML runs after the rewriter,
// on the bytes it wrote, and is itself read per chunk: whatever the
// browser makes of them, a srcdoc, ping, id or tag the rewriter spells is
// defused as the author's own would be. The rewriter adds nothing of its
// own besides: it swaps bytes that hold no quote, "<", ">", backtick,
// space or control character for a URL that holds none of them either
// (SafeUploadURL), nor an end ("-", "!", "]") that a ">" after it could
// make a comment's or a CDATA section's close; at worst a text shows
// another URL. A link it can't write so stays as written, as does every
// link where Env.Uploads is nil or says it is no upload's. What it
// resolves goes into Env.Links, as a markdown link's target does. The
// hrefs Env.Refuses refuses are blanked after, in the whole render,
// wherever a browser may read them, each structural byte kept in its
// place so that no token boundary moves (dropRefusedHrefs).

package render

import (
	"bytes"
	"fmt"
	gohtml "html"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// uploadAttrs: raw, before it is defused, with its tags' relative upload
// links resolved; raw itself where the render has no Env.Uploads. The
// hrefs Env.Refuses refuses are blanked in the whole render after
// (Markdown), so a resolved link is the upload's own URL by then.
func (r *zoneRenderer) uploadAttrs(raw []byte) []byte {
	if r.env == nil || r.env.Uploads == nil {
		return raw
	}
	return resolveUploadAttrs(raw, r.env.Uploads, r.env.Links)
}

// dropRefusedHrefs: raw, a whole render as the browser gets it, with
// every href or xlink:href attribute a browser may read in it whose link
// refuses refuses blanked, wherever it stands: no context is read (a
// browser mixes them: raw text, then foreign content in an <svg>, a
// <template>, a <noscript> read with scripting on or off; a tag raw HTML
// leaves open taking in the markdown text after it), so the name is
// looked for at every position, in a tag, a comment, raw text, text or
// another attribute's value alike, and its value read from there as the
// browser would (hrefMatches). That blanks an href that is only text too
// (a comment's, a code sample's): the price of failing closed. So does
// what runs on past raw's end (a value, the name or its "=" left open),
// which the page raw is put in would go on.
//
// Blanked, never cut: each byte of the name and the value becomes "_",
// but for those that are structure in some context the browser may read
// them in (blankHref): whitespace, "<", ">", quotes, backtick, "=", "/".
// So the length and every token boundary stay where defuse and this scan
// saw them: removing bytes, or putting others in, moves them, and each
// move rebuilds what defuse or the scan judged on the old ones (a tag, an
// attribute name taking the "=" or the quote after it, a url(#…)). A "_"
// starts no tag, name, entity or href; what is left, ____="__/__/_", is
// inert. An href, refused or not, whose name or value overlaps a blanked
// one is blanked whole too, to a fixpoint: its value would read
// otherwise.
func dropRefusedHrefs(raw []byte, refuses func(string) bool) []byte {
	all, refused := hrefMatches(raw, refuses)
	if !slices.Contains(refused, true) {
		return raw
	}
	out := slices.Clone(raw)
	// The fixpoint: a run of hrefs (by start) each overlapping the run's
	// reach so far is blanked whole where one of them is refused.
	for i := 0; i < len(all); {
		s, e, blank := all[i][0], all[i][1], refused[i]
		j := i + 1
		for ; j < len(all) && all[j][0] < e; j++ {
			e, blank = max(e, all[j][1]), blank || refused[j]
		}
		if blank {
			blankHref(out[s:e])
		}
		i = j
	}
	return out
}

// blankHref: b with each byte "_" but ASCII whitespace, "<", ">", '"',
// "'", backtick, "=" and "/", which stay.
func blankHref(b []byte) {
	for k, c := range b {
		if !attrSpace(c) && !strings.ContainsRune("<>\"'`=/", rune(c)) {
			b[k] = '_'
		}
	}
}

// hrefMatches: every href or xlink:href attribute a browser may read in
// raw (hrefAttrAt), by start: from its name to past its value, to raw's
// end where it runs on (the value, a name or its "=" unfinished); refused:
// for each, whether it is blanked: those running on, and those whose link
// refuses refuses. Links are asked up to a budget, a few times raw's
// length: overlapping values may hold far more, each asked anew at a cost
// growing with its length: past it every href with a value is blanked.
func hrefMatches(raw []byte, refuses func(string) bool) (all [][2]int, refused []bool) {
	var stops [3]int // valueStop's
	for k := range stops {
		stops[k] = -2
	}
	budget := 4*len(raw) + 1024
	for i := 0; i+4 <= len(raw); i++ {
		if raw[i]|0x20 != 'h' || asciiLower(raw[i:i+4]) != "href" {
			continue
		}
		start, vs, ve, end := hrefAttrAt(raw, i, &stops)
		if end < 0 {
			continue
		}
		all = append(all, [2]int{start, end})
		blank := false
		switch {
		case ve < 0:
			blank = true
		case ve == vs:
		case budget-(ve-vs) < 0:
			budget, blank = -1, true
		default:
			budget -= ve - vs
			blank = refusedHref(raw[vs:ve], refuses)
		}
		refused = append(refused, blank)
	}
	return all, refused
}

// hrefAttrAt: the attribute whose name "href" is at i (an "xlink:" just
// before it its own), as a browser reads it from there: optional space,
// "=", optional space and a value, quoted to its quote, else to a space or
// ">"; from start to end, its value from vs to ve. end -1: no "=" follows
// the name; ve -1 (end raw's end): it runs on past raw's end.
func hrefAttrAt(raw []byte, i int, stops *[3]int) (start, vs, ve, end int) {
	start = i
	if i >= 6 && asciiLower(raw[i-6:i]) == "xlink:" {
		start = i - 6
	}
	p := skipAttrSpace(raw, i+4)
	if p < len(raw) && raw[p] != '=' {
		return start, 0, 0, -1
	}
	if p >= len(raw) {
		return start, -1, -1, len(raw)
	}
	vs = skipAttrSpace(raw, p+1)
	if vs >= len(raw) {
		return start, -1, -1, len(raw)
	}
	switch raw[vs] {
	case '"':
		ve = valueStop(raw, vs+1, 0, stops)
		end = ve + 1
		vs++
	case '\'':
		ve = valueStop(raw, vs+1, 1, stops)
		end = ve + 1
		vs++
	default:
		ve = valueStop(raw, vs, 2, stops)
		end = ve
	}
	if ve < 0 {
		return start, -1, -1, len(raw)
	}
	return start, vs, ve, end
}

// valueStop: the first byte at or past p that ends a value of kind k: a
// '"' (0), a "'" (1), a space or ">" (2); -1: none. stops[k] keeps the
// last answer (-2: none yet), so that, asked at growing p, the bytes are
// looked at once each.
func valueStop(raw []byte, p, k int, stops *[3]int) int {
	if s := stops[k]; s == -1 || s >= p {
		return s
	}
	j := -1
	switch k {
	case 0:
		j = bytes.IndexByte(raw[p:], '"')
	case 1:
		j = bytes.IndexByte(raw[p:], '\'')
	default:
		j = slices.IndexFunc(raw[p:], func(b byte) bool { return attrSpace(b) || b == '>' })
	}
	if j >= 0 {
		j += p
	}
	stops[k] = j
	return j
}

// refusedHref: whether the link in val, an href's value decoded as a
// browser reads it, is one refuses refuses.
func refusedHref(val []byte, refuses func(string) bool) bool {
	dec, _ := decodeAttr(val)
	link := ""
	if u := attrURLs(dec, false); len(u) == 1 {
		link = dec[u[0][0]:u[0][1]]
	}
	return refuses(link)
}

// resolveUploadAttrs: raw with each link uploads resolves in its src,
// href, poster and srcset values as the URL it gives, escaped; every other
// byte as it was. Each URL it writes goes into links (nil: nowhere).
func resolveUploadAttrs(raw []byte, uploads func(href string) (string, bool), links *[]string) []byte {
	var out []byte
	last := 0
	for _, v := range uploadAttrSpans(raw) {
		if !v.upload {
			continue
		}
		val := raw[v.start:v.end]
		dec, at := decodeAttr(val)
		for _, u := range attrURLs(dec, v.srcset) {
			url, esc, ok := resolvedAttrURL(val, dec, at, u, uploads, v.srcset)
			if !ok {
				continue
			}
			if links != nil {
				*links = append(*links, url)
			}
			out = append(out, raw[last:v.start+at[u[0]]]...)
			out = append(out, esc...)
			last = v.start + at[u[1]]
		}
	}
	if out == nil {
		return raw
	}
	return append(out, raw[last:]...)
}

// resolvedAttrURL: the URL that the link at u (a span of dec, the decoded
// val, whose bytes start at at[i] in val) is written as, and escaped; ok
// false: it stays as written (no upload's, or not to be written safely).
func resolvedAttrURL(val []byte, dec string, at []int, u [2]int, uploads func(string) (string, bool), srcset bool) (url, esc string, ok bool) {
	link, ok := attrLink(val, dec, at, u)
	if !ok {
		return "", "", false
	}
	if url, ok = uploads(link); !ok {
		return "", "", false
	}
	esc, ok = SafeUploadURL(url, srcset)
	return url, esc, ok
}

// attrLink: the link at u (as resolvedAttrURL has it), decoded; ok false
// where it stays as written whatever it names.
func attrLink(val []byte, dec string, at []int, u [2]int) (string, bool) {
	rs, re := at[u[0]], at[u[1]]
	for _, b := range val[rs:re] {
		if attrSyntaxByte(b) {
			return "", false
		}
	}
	// A character reference written without its ";" just before the link
	// (srcset's "&#44") would read the URL's first characters as its own.
	if u[0] > 0 && val[at[u[0]-1]] == '&' && val[rs-1] != ';' {
		return "", false
	}
	// A tab or line break decoded from a character reference (&#9;) is
	// dropped from the URL by the browser, so the link names another file
	// than the one resolved here: left as written.
	link := dec[u[0]:u[1]]
	if strings.ContainsAny(link, "\t\n\r") {
		return "", false
	}
	return link, true
}

// AttrLink: a link in a raw-HTML tag's src, href, poster or srcset value
// (AttrLinks): the bytes it is written in (Start, End) and the link those
// bytes decode to, in a srcset or not; Refused: one the render leaves as
// written whatever it names (attrLink; EveryAttrLink alone has these).
// Unshown: a srcset's candidate with words after it that are no sizes
// ("My Deck.pdf 1x"), which a browser drops: it shows no file.
type AttrLink struct {
	Start, End               int
	Link                     string
	Srcset, Refused, Unshown bool
}

// srcsetSizesRE: what may follow a candidate's URL in a srcset: its sizes
// ("2x", "300w", "200h"), up to a "," or the value's end.
var srcsetSizesRE = regexp.MustCompile(`^(?:[ \t\n\f\r]+[-+0-9.eE]+[wxh])*[ \t\n\f\r]*(?:,|$)`)

// AttrLinks: the links in text (a page's, code masked) that the render
// may resolve as uploads (Env.Uploads) in raw HTML, each once, in order:
// every start tag read alone from its own "<", so that each tag the
// render reads in any chunk of raw HTML (an inline tag, an HTML block,
// read on from the chunk's start) is read here the same, up to its ">";
// more is found (a tag inside a comment or another tag's value), never
// less. Links the render leaves as written whatever they name are left
// out (attrLink). A move re-points them (pages' moved upload links).
func AttrLinks(text []byte) []AttrLink {
	return attrLinks(text, false)
}

// EveryAttrLink: AttrLinks' links and those it leaves out, these decoded
// as a browser reads the value and marked Refused: a move's
// walk (pages' linkRefs) checks every link a browser opens, not only the ones the
// render may resolve as uploads.
func EveryAttrLink(text []byte) []AttrLink {
	return attrLinks(text, true)
}

// AttrValue: where the value of an attribute of a raw-HTML start tag is
// written (Start, End: its bytes, without the quotes), and whether it is
// a srcset's.
type AttrValue struct {
	Start, End int
	Srcset     bool
}

// AttrValues: the values of every attribute of every start tag in text (a
// page's, code masked), each once, in order, read as AttrLinks reads its
// tags (each from its own "<"): where a link written into raw HTML is to
// be escaped for its value (data-src, title and the rest too, not only the
// ones the render resolves), and never anywhere outside a tag.
func AttrValues(text []byte) []AttrValue {
	var out []AttrValue
	seen := map[int]bool{}
	for i := 0; i < len(text); i++ {
		if text[i] != '<' || i+1 >= len(text) || !asciiLetter(text[i+1]) {
			continue
		}
		end, spans := tagAttrs(text, tagNameEnd(text, i+1), true)
		if end < 0 {
			continue
		}
		for _, v := range spans {
			if !seen[v.start] {
				seen[v.start] = true
				out = append(out, AttrValue{v.start, v.end, v.srcset})
			}
		}
	}
	slices.SortFunc(out, func(a, b AttrValue) int { return a.Start - b.Start })
	return out
}

// attrLinks: AttrLinks' links, and the refused ones too where refused.
func attrLinks(text []byte, refused bool) []AttrLink {
	var out []AttrLink
	seen := map[int]bool{}
	for i := 0; i < len(text); i++ {
		if text[i] != '<' || i+1 >= len(text) || !asciiLetter(text[i+1]) {
			continue
		}
		end, spans := tagAttrs(text, tagNameEnd(text, i+1), false)
		if end < 0 { // runs to text's end: no tag the render reads
			continue
		}
		for _, v := range spans {
			if seen[v.start] {
				continue
			}
			seen[v.start] = true
			val := text[v.start:v.end]
			dec, at := decodeAttr(val)
			for _, u := range attrURLs(dec, v.srcset) {
				link, ok := attrLink(val, dec, at, u)
				if !ok && refused {
					link = dec[u[0]:u[1]]
				}
				if ok || refused {
					out = append(out, AttrLink{v.start + at[u[0]], v.start + at[u[1]], link, v.srcset, !ok,
						v.srcset && !srcsetSizesRE.MatchString(dec[u[1]:])})
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b AttrLink) int { return a.Start - b.Start })
	return out
}

// attrSyntaxByte: whether b ends or opens something in a tag (a value, an
// attribute, the tag), or is a space or control character.
func attrSyntaxByte(b byte) bool {
	return b <= ' ' || b == 0x7f || strings.IndexByte("\"'<>`", b) >= 0
}

// EncodeAttrSyntax: url with each byte attrSyntaxByte names
// percent-encoded (a space as %20), as a browser sends it: the address it
// opens is the same, and the attribute can hold it (SafeUploadURL).
func EncodeAttrSyntax(url string) string {
	var b strings.Builder
	for i := 0; i < len(url); i++ {
		if attrSyntaxByte(url[i]) {
			fmt.Fprintf(&b, "%%%02X", url[i])
		} else {
			b.WriteByte(url[i])
		}
	}
	return b.String()
}

// SafeUploadURL: url escaped for an attribute's value, as the render
// writes it there and a move does (pages.attrHref); ok false where it
// holds what attrSyntaxByte names, a "," in a srcset (where it would cut
// the URL), ends in "-", "!" or "]", or is something defuseHTML changes
// (a URL ending in srcdoc, ping or /id: defence in depth, as defuseHTML
// runs on the rewritten bytes anyway).
func SafeUploadURL(url string, srcset bool) (string, bool) {
	if url == "" || strings.ContainsAny(url[len(url)-1:], "-!]") || (srcset && strings.Contains(url, ",")) {
		return "", false
	}
	for i := 0; i < len(url); i++ {
		if attrSyntaxByte(url[i]) {
			return "", false
		}
	}
	esc := gohtml.EscapeString(url)
	if string(defuseHTML([]byte(esc))) != esc {
		return "", false
	}
	return esc, true
}

// attrSpan: where an attribute value that may hold links is in the raw
// HTML; srcset: a srcset's list of URLs, else one URL; upload: its links
// may be uploads' (src, href, poster, srcset; not xlink:href).
type attrSpan struct {
	start, end     int
	srcset, upload bool
}

// uploadAttrSpans: the values of src, href, poster, srcset and
// xlink:href in raw's start tags that end in raw, in order; not in a
// comment, an end tag or the text of an element that holds no tags
// (rawTextElems), as a browser with scripting on reads them. Where markup
// runs to raw's end, nothing more.
func uploadAttrSpans(raw []byte) []attrSpan {
	var spans []attrSpan
	for i := 0; i < len(raw); {
		j := bytes.IndexByte(raw[i:], '<')
		if j < 0 {
			break
		}
		next, tag := markupAt(raw, i+j)
		spans = append(spans, tag...)
		if next < 0 {
			break
		}
		i = next
	}
	return spans
}

// markupAt: where what starts with the "<" at i ends, and its upload
// attributes' values if it is a start tag; -1: it runs to raw's end.
func markupAt(raw []byte, i int) (next int, spans []attrSpan) {
	rest := raw[i+1:]
	switch {
	case bytes.HasPrefix(rest, []byte("!--")):
		return commentEnd(raw, i+4), nil
	case len(rest) > 0 && (rest[0] == '!' || rest[0] == '?'):
		return closeAfter(raw, i+2), nil
	case len(rest) > 1 && rest[0] == '/' && asciiLetter(rest[1]):
		end, _ := tagAttrs(raw, tagNameEnd(raw, i+2), false)
		return end, nil
	case len(rest) > 0 && rest[0] == '/':
		return closeAfter(raw, i+2), nil
	case len(rest) > 0 && asciiLetter(rest[0]):
		return startTag(raw, i)
	}
	return i + 1, nil
}

// startTag: where the start tag at i ends, past the text of an element
// that holds no tags, and its upload attributes' values; -1: the tag runs
// to raw's end.
func startTag(raw []byte, i int) (int, []attrSpan) {
	nameEnd := tagNameEnd(raw, i+1)
	end, spans := tagAttrs(raw, nameEnd, false)
	if end < 0 {
		return -1, nil
	}
	name := asciiLower(raw[i+1 : nameEnd])
	if name == "plaintext" {
		return len(raw), spans
	}
	if rawTextElems[name] {
		return rawTextEnd(raw, end, name), spans
	}
	return end, spans
}

// rawTextElems: the elements whose text a browser with scripting on reads
// as no tags up to their end tag.
var rawTextElems = map[string]bool{
	"script": true, "style": true, "xmp": true, "iframe": true, "noembed": true,
	"noframes": true, "noscript": true, "textarea": true, "title": true,
}

// rawTextEnd: where the end tag of name after p starts; len(raw) when it
// has none.
func rawTextEnd(raw []byte, p int, name string) int {
	for p < len(raw) {
		j := bytes.Index(raw[p:], []byte("</"))
		if j < 0 {
			break
		}
		p += j
		e := p + 2 + len(name)
		if e < len(raw) && asciiLower(raw[p+2:e]) == name && (attrSpace(raw[e]) || raw[e] == '/' || raw[e] == '>') {
			return p
		}
		p += 2
	}
	return len(raw)
}

// commentEnd: where the comment whose text starts at p ends ("-->",
// "--!>", or at once "<!-->", "<!--->"); -1: at raw's end.
func commentEnd(raw []byte, p int) int {
	rest := raw[p:]
	switch {
	case bytes.HasPrefix(rest, []byte(">")):
		return p + 1
	case bytes.HasPrefix(rest, []byte("->")):
		return p + 2
	}
	end := -1
	if j := bytes.Index(rest, []byte("-->")); j >= 0 {
		end = p + j + 3
	}
	if j := bytes.Index(rest, []byte("--!>")); j >= 0 && (end < 0 || p+j+4 < end) {
		end = p + j + 4
	}
	return end
}

// closeAfter: past the first ">" from p (a bogus comment's end); -1: none.
func closeAfter(raw []byte, p int) int {
	j := bytes.IndexByte(raw[p:], '>')
	if j < 0 {
		return -1
	}
	return p + j + 1
}

// tagNameEnd: where the tag name from p ends.
func tagNameEnd(raw []byte, p int) int {
	for p < len(raw) && !attrSpace(raw[p]) && raw[p] != '/' && raw[p] != '>' {
		p++
	}
	return p
}

// linkAttrs: the attributes whose values may hold links (attrSpan), by
// name, each with what kind of value it is.
var linkAttrs = map[string]attrSpan{
	"src": {upload: true}, "href": {upload: true}, "poster": {upload: true},
	"srcset": {upload: true, srcset: true}, "xlink:href": {},
}

// tagAttrs: where the tag whose attributes start at p ends (past its ">")
// and the values of its upload attributes (every attribute's where
// every: a srcset's marked so); -1: it runs to raw's end (no spans).
func tagAttrs(raw []byte, p int, every bool) (int, []attrSpan) {
	var spans []attrSpan
	for {
		for p < len(raw) && (attrSpace(raw[p]) || raw[p] == '/') {
			p++
		}
		if p >= len(raw) {
			return -1, nil
		}
		if raw[p] == '>' {
			return p + 1, spans
		}
		nameStart := p
		p = attrNameEnd(raw, p+1) // a first "=" is the name's
		name := asciiLower(raw[nameStart:p])
		p = skipAttrSpace(raw, p)
		if p >= len(raw) {
			return -1, nil
		}
		if raw[p] != '=' {
			continue
		}
		vs, ve, next := attrValue(raw, skipAttrSpace(raw, p+1))
		if next < 0 {
			return -1, nil
		}
		if span, ok := linkAttrs[name]; (ok || every) && ve > vs {
			span.start, span.end, span.srcset = vs, ve, name == "srcset"
			spans = append(spans, span)
		}
		p = next
	}
}

// attrNameEnd: where the attribute name going on at p ends.
func attrNameEnd(raw []byte, p int) int {
	for p < len(raw) && !attrSpace(raw[p]) && raw[p] != '/' && raw[p] != '>' && raw[p] != '=' {
		p++
	}
	return p
}

// attrValue: the value at p, from vs to ve, and where what follows it
// starts; next -1: it runs to raw's end. ">" at p: an empty value.
func attrValue(raw []byte, p int) (vs, ve, next int) {
	if p >= len(raw) {
		return 0, 0, -1
	}
	if q := raw[p]; q == '"' || q == '\'' {
		j := bytes.IndexByte(raw[p+1:], q)
		if j < 0 {
			return 0, 0, -1
		}
		return p + 1, p + 1 + j, p + 2 + j
	}
	e := p
	for e < len(raw) && !attrSpace(raw[e]) && raw[e] != '>' {
		e++
	}
	if e >= len(raw) {
		return 0, 0, -1
	}
	return p, e, e
}

func skipAttrSpace(raw []byte, p int) int {
	for p < len(raw) && attrSpace(raw[p]) {
		p++
	}
	return p
}

// attrSpace: HTML's ASCII whitespace.
func attrSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\f' || b == '\r'
}

func asciiLetter(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func asciiDigit(b byte) bool { return b >= '0' && b <= '9' }

func hexDigit(b byte) bool { return asciiDigit(b) || b >= 'a' && b <= 'f' || b >= 'A' && b <= 'F' }

func asciiAlnum(b byte) bool { return asciiLetter(b) || asciiDigit(b) }

// asciiLower: b with A-Z as a-z only, as HTML folds names ("ſrc" is not
// "src").
func asciiLower(b []byte) string {
	out := []byte(string(b))
	for i, c := range out {
		if c >= 'A' && c <= 'Z' {
			out[i] = c + 'a' - 'A'
		}
	}
	return string(out)
}

// decodeAttr: val's character references decoded as a browser decodes an
// attribute value's, and for each byte of it (and its end) where in val
// it was written.
func decodeAttr(val []byte) (string, []int) {
	var dec []byte
	var at []int
	for i := 0; i < len(val); {
		n, text := attrCharRef(val, i)
		if n == 0 {
			n, text = 1, val[i:i+1]
		}
		for range text {
			at = append(at, i)
		}
		dec = append(dec, text...)
		i += n
	}
	return string(dec), append(at, len(val))
}

// attrCharRef: the length and text of the character reference at i in an
// attribute value; n 0: none there.
func attrCharRef(val []byte, i int) (n int, text []byte) {
	if val[i] != '&' || i+1 >= len(val) {
		return 0, nil
	}
	if val[i+1] == '#' {
		return numericCharRef(val, i)
	}
	return namedCharRef(val, i)
}

// numericCharRef: "&#" digits, or "&#x" hex digits, and maybe ";".
func numericCharRef(val []byte, i int) (int, []byte) {
	j, digit, base := i+2, asciiDigit, 10
	if j < len(val) && (val[j] == 'x' || val[j] == 'X') {
		j, digit, base = j+1, hexDigit, 16
	}
	start := j
	j, ok := refEnd(val, j, digit)
	if !ok {
		return 0, nil
	}
	// The number by hand, held at 0x110000 once past Unicode's last (the
	// browser's U+FFFD; html.UnescapeString wraps, and leaves "&#9"
	// without ";" as it is); UnescapeString then maps what HTML maps (0,
	// surrogates and past Unicode to U+FFFD, 0x80-0x9F as Windows-1252).
	n := 0
	for _, c := range val[start:j] {
		if c == ';' {
			break
		}
		n = min(n*base+hexValue(c), 0x110000)
	}
	return j - i, []byte(gohtml.UnescapeString("&#" + strconv.Itoa(n) + ";"))
}

// hexValue: the value of the hex digit c.
func hexValue(c byte) int {
	switch {
	case c >= 'a':
		return int(c-'a') + 10
	case c >= 'A':
		return int(c-'A') + 10
	}
	return int(c - '0')
}

// namedCharRef: "&" a name and ";", a name HTML has; without ";" only
// one of the old names whole, and no "=" after it (as a browser reads an
// attribute; html.UnescapeString reads text, taking a name's start).
func namedCharRef(val []byte, i int) (int, []byte) {
	j, ok := refEnd(val, i+1, asciiAlnum)
	if !ok {
		return 0, nil
	}
	ref := string(val[i:j])
	if ref == "&fjlig;" { // the one name that stands for ASCII letters
		return j - i, []byte("fj")
	}
	d := gohtml.UnescapeString(ref)
	semi := val[j-1] == ';'
	// What isn't decoded whole leaves the name's end (an ASCII letter or
	// digit) in the text, before the ";" if there is one; no other
	// reference stands for an ASCII letter or digit.
	tail := d
	if semi {
		tail = strings.TrimSuffix(d, ";")
	}
	if tail != "" && asciiAlnum(tail[len(tail)-1]) || !semi && j < len(val) && val[j] == '=' {
		return 0, nil
	}
	return j - i, []byte(d)
}

// refEnd: past a reference's run of digit from j and its ";" if one
// follows; ok false: no such run.
func refEnd(val []byte, j int, digit func(byte) bool) (int, bool) {
	start := j
	for j < len(val) && digit(val[j]) {
		j++
	}
	if j == start {
		return j, false
	}
	if j < len(val) && val[j] == ';' {
		j++
	}
	return j, true
}

// attrURLs: the spans of dec that are URLs: one, without the spaces and
// control characters a URL parser strips at its ends, or each candidate's
// URL in a srcset.
func attrURLs(dec string, srcset bool) [][2]int {
	if srcset {
		return srcsetURLs(dec)
	}
	a, b := 0, len(dec)
	for a < b && dec[a] <= ' ' {
		a++
	}
	for b > a && dec[b-1] <= ' ' {
		b--
	}
	if a == b {
		return nil
	}
	return [][2]int{{a, b}}
}

// srcsetURLs: the URLs of a srcset's candidates, as HTML parses them:
// past spaces and commas, up to a space; trailing commas end it, else its
// descriptors run to a "," outside parentheses.
func srcsetURLs(s string) [][2]int {
	var urls [][2]int
	p := 0
	for {
		for p < len(s) && (attrSpace(s[p]) || s[p] == ',') {
			p++
		}
		if p >= len(s) {
			return urls
		}
		start := p
		for p < len(s) && !attrSpace(s[p]) {
			p++
		}
		end := p
		for end > start && s[end-1] == ',' {
			end--
		}
		if end > start {
			urls = append(urls, [2]int{start, end})
		}
		if end < p {
			continue
		}
		p = descriptorsEnd(s, p)
	}
}

// descriptorsEnd: past the "," that ends the descriptors from p, outside
// parentheses; len(s) when none does.
func descriptorsEnd(s string, p int) int {
	depth := 0
	for ; p < len(s); p++ {
		switch {
		case s[p] == '(':
			depth = 1
		case s[p] == ')':
			depth = 0
		case s[p] == ',' && depth == 0:
			return p + 1
		}
	}
	return p
}
