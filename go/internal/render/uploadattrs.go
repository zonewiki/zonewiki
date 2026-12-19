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
// resolves goes into Env.Links, as a markdown link's target does.

package render

import (
	"bytes"
	gohtml "html"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// uploadAttrs: raw, before it is defused, without the href attributes
// Env.Refuses refuses (dropRefused) and with its tags' relative upload
// links resolved; raw itself where the render has neither Env.Refuses
// nor Env.Uploads.
func (r *zoneRenderer) uploadAttrs(raw []byte) []byte {
	if r.env == nil {
		return raw
	}
	if r.env.Refuses != nil {
		raw = r.dropRefused(raw)
	}
	if r.env.Uploads == nil {
		return raw
	}
	return resolveUploadAttrs(raw, r.env.Uploads, r.env.Links)
}

// dropRefused: raw, a chunk of raw HTML (an inline tag, an HTML block),
// without the hrefs dropRefusedHrefsAs drops, read both alone and on from
// the chunks before it that left a browser inside something
// (zoneRenderer.htmlCarry): a <noscript> opened in one inline tag and
// closed in the next one's comment makes the link after it live. Alone is
// how the browser reads raw where the markup between closes what was left
// open (a tag, a bogus comment), on from them where nothing between does
// (a comment, an element's text). Read as a browser with scripting on,
// as one with it off (a <noscript>'s links live), and as one in foreign
// content (htmlReading.markup: inside <svg> or <math> an <xmp>'s or a
// <style>'s text is markup, which the reader doesn't model), each with
// its own carry, as defuse leaves the bytes (htmlReading.defused), until no
// reading finds more: dropping one may change what another reads. What a
// chunk left open is carried on, as carryOn's short stand-in, until a
// chunk closes it.
func (r *zoneRenderer) dropRefused(raw []byte) []byte {
	reads := [3]htmlReading{{scripting: true, defused: true}, {defused: true}, {defused: true, markup: true}}
	for k := range reads {
		reads[k].noStyle = r.env.NoStyle
	}
	for {
		out := raw
		for k, rd := range reads {
			carry := r.htmlCarry[k]
			out = dropRefusedHrefsAs(append(slices.Clip(carry), out...), len(carry), r.env.Uploads, r.env.Refuses, rd)[len(carry):]
			out = dropRefusedHrefsAs(out, 0, r.env.Uploads, r.env.Refuses, rd)
		}
		if len(out) == len(raw) { // only drops: the same length, the same bytes
			break
		}
		raw = out
	}
	for k, rd := range reads {
		r.htmlCarry[k] = carryOn(append(slices.Clip(r.htmlCarry[k]), raw...), rd)
	}
	return raw
}

// dropRefusedHrefsAs: raw without each href or xlink:href attribute (its
// name, "=" and value) at or past from whose link, decoded as a browser
// reads it, refuses refuses and uploads (nil: none) doesn't resolve in an
// href: such a link has no target, as a refused markdown link has none;
// without a tag's last attribute where it runs to raw's end, whatever
// its name (cut: what follows may make it an href). Raw read as rd says
// (readRawHTML); every other byte as it was; what is left of the tag is
// defused after, as the author's own would be.
func dropRefusedHrefsAs(raw []byte, from int, uploads func(string) (string, bool), refuses func(string) bool, rd htmlReading) []byte {
	var out []byte
	last := 0
	spans, unclosed, _ := readRawHTML(raw, rd)
	for _, v := range append(spans, unclosed...) {
		if v.attrStart < from || !v.href && !v.cut {
			continue
		}
		if !v.cut {
			dec, _ := decodeAttr(raw[v.start:v.end])
			link := ""
			if u := attrURLs(dec, false); len(u) == 1 {
				link = dec[u[0][0]:u[0][1]]
			}
			if uploads != nil && v.upload {
				if _, ok := uploads(link); ok {
					continue
				}
			}
			if !refuses(link) {
				continue
			}
		}
		out = append(out, raw[last:v.attrStart]...)
		last = v.attrEnd
	}
	if out == nil {
		return raw
	}
	return append(out, raw[last:]...)
}

// carryOn: what of raw, read as rd says, the next chunk is read on from
// (zoneRenderer.htmlCarry): nil where raw leaves the browser inside
// nothing, else what it is inside, from its "<": as written where that is
// short, else a short stand-in that a browser reads on from as it reads
// on from the whole, so a carry stays short however long what is left open
// grows (a comment, an element's text, a quoted value running over many
// chunks): a comment's start and its last bytes (its end may straddle the
// chunks), a bogus comment's start (only a ">" ends it), an element's start
// tag and the last bytes of its text, or a tag (tagCarry).
func carryOn(raw []byte, rd htmlReading) []byte {
	_, _, p := readRawHTML(raw, rd)
	if p < 0 {
		return nil
	}
	if raw = raw[p:]; len(raw) <= carryShort {
		return slices.Clone(raw)
	}
	rest := raw[1:]
	switch {
	case bytes.HasPrefix(rest, []byte("!--")):
		return append([]byte("<!-- "), raw[len(raw)-3:]...)
	case rest[0] == '!' || rest[0] == '?' || rest[0] == '/' && !asciiLetter(rest[1]):
		return []byte("<?")
	case rest[0] == '/':
		return tagCarry(raw, tagNameEnd(raw, 2))
	}
	nameEnd := tagNameEnd(raw, 1)
	end, _ := tagAttrs(raw, nameEnd)
	if end < 0 {
		return tagCarry(raw, nameEnd)
	}
	name := asciiLower(raw[1:nameEnd])
	if name == "plaintext" {
		return []byte("<plaintext>")
	}
	text := raw[end:]
	if tail := len(name) + 2; len(text) > tail { // "</" and the name, its end straddling
		text = text[len(text)-tail:]
	}
	return append([]byte("<"+name+">"), text...)
}

// carryShort: the length up to which carryOn carries what is left open as
// written.
const carryShort = 64

// tagCarry: carryOn's stand-in for raw, a start or end tag running to
// raw's end whose name ends at p: its "<" and name, then where its last
// attribute is (tagAttrs): none, a name, past a name, past its "=", in a
// quoted value (its quote) or an unquoted one. The attributes' names and
// values are not: what the next chunk holds of them starts before its
// from (dropRefusedHrefsAs), and its alone reading cut them.
func tagCarry(raw []byte, p int) []byte {
	if p >= len(raw) {
		return slices.Clone(raw) // the name goes on
	}
	out := slices.Clone(raw[:p])
	for {
		for p < len(raw) && (attrSpace(raw[p]) || raw[p] == '/') {
			p++
		}
		if p >= len(raw) {
			return append(out, ' ')
		}
		p = attrNameEnd(raw, p+1)
		if p >= len(raw) {
			return append(out, " a"...)
		}
		if q := skipAttrSpace(raw, p); q >= len(raw) {
			return append(out, " a "...)
		} else if p = q; raw[p] != '=' {
			continue
		}
		v := skipAttrSpace(raw, p+1)
		_, _, next := attrValue(raw, v)
		switch {
		case next >= 0:
			p = next
			continue
		case v >= len(raw):
			return append(out, " a="...)
		case raw[v] == '"' || raw[v] == '\'':
			return append(out, ' ', 'a', '=', raw[v])
		}
		return append(out, " a=a"...)
	}
}

// resolveUploadAttrs: raw with each link uploads resolves in its src,
// href, poster and srcset values as the URL it gives, escaped; every other
// byte as it was. Each URL it writes goes into links (nil: nowhere).
func resolveUploadAttrs(raw []byte, uploads func(href string) (string, bool), links *[]string) []byte {
	var out []byte
	last := 0
	for _, v := range uploadAttrSpans(raw, htmlReading{scripting: true}) {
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
// bytes decode to, in a srcset or not.
type AttrLink struct {
	Start, End int
	Link       string
	Srcset     bool
}

// AttrLinks: the links in text (a page's, code masked) that the render
// may resolve as uploads (Env.Uploads) in raw HTML, each once, in order:
// every start tag read alone from its own "<", so that each tag the
// render reads in any chunk of raw HTML (an inline tag, an HTML block,
// read on from the chunk's start) is read here the same, up to its ">";
// more is found (a tag inside a comment or another tag's value), never
// less. Links the render leaves as written whatever they name are left
// out (attrLink). A move re-points them (pages' moved upload links).
func AttrLinks(text []byte) []AttrLink {
	var out []AttrLink
	seen := map[int]bool{}
	for i := 0; i < len(text); i++ {
		if text[i] != '<' || i+1 >= len(text) || !asciiLetter(text[i+1]) {
			continue
		}
		end, spans := tagAttrs(text, tagNameEnd(text, i+1))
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
				if link, ok := attrLink(val, dec, at, u); ok {
					out = append(out, AttrLink{v.start + at[u[0]], v.start + at[u[1]], link, v.srcset})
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
// HTML; srcset: a srcset's list of URLs, else one URL. attrStart and
// attrEnd: where the whole attribute is, its name to past its value;
// upload: its links may be uploads' (src, href, poster, srcset); href: it
// is an href or an xlink:href (dropRefusedHrefsAs); cut: the last
// attribute of a tag running to raw's end, itself unfinished (attrStart
// to raw's end; no value).
type attrSpan struct {
	start, end         int
	srcset             bool
	attrStart, attrEnd int
	upload, href, cut  bool
}

// uploadAttrSpans: the values of src, href, poster, srcset and
// xlink:href in raw's start tags that end in raw, in order; not in a
// comment, an end tag or the text of an element that holds no tags
// (rawTextElems), as a browser reads them as rd says. Where markup runs
// to raw's end, nothing more.
func uploadAttrSpans(raw []byte, rd htmlReading) []attrSpan {
	spans, _, _ := readRawHTML(raw, rd)
	return spans
}

// htmlReading: how readRawHTML reads raw HTML. scripting: as a browser
// with scripting on (a <noscript>'s text holds no tags) or off; defused:
// as defuse leaves it, the tags it escapes (defusedTagRE's, and a <style>
// where noStyle) text, so what they hold is markup; else as written;
// markup: no element's text is raw (rawTextElems, <plaintext>), as in
// foreign content, so whatever a browser may read as a tag is one.
type htmlReading struct {
	scripting, defused, noStyle, markup bool
}

// textAt: whether rd reads the tag whose "<" is at i as text: defuse
// escapes it.
func (rd htmlReading) textAt(raw []byte, i int) bool {
	if !rd.defused {
		return false
	}
	w := raw[i:min(i+12, len(raw))] // the longest such start, "</optgroup>", fits
	return startsMatch(defusedTagRE, w) || rd.noStyle && startsMatch(styleTagRE, w)
}

// startsMatch: whether re matches at b's start.
func startsMatch(re *regexp.Regexp, b []byte) bool {
	loc := re.FindIndex(b)
	return loc != nil && loc[0] == 0
}

// readRawHTML: uploadAttrSpans's spans; unclosed: those of a start tag
// running to raw's end, its last attribute cut where it is unfinished;
// open: where what raw ends inside starts (a tag, a comment or an element
// that holds no tags, its "<"), -1: nothing.
func readRawHTML(raw []byte, rd htmlReading) (spans, unclosed []attrSpan, open int) {
	for i := 0; i < len(raw); {
		j := bytes.IndexByte(raw[i:], '<')
		if j < 0 {
			break
		}
		next, tag, inside := markupAt(raw, i+j, rd)
		if next < 0 {
			return spans, tag, i + j
		}
		spans = append(spans, tag...)
		if inside {
			return spans, nil, i + j
		}
		i = next
	}
	return spans, nil, -1
}

// markupAt: where what starts with the "<" at i ends, and its upload
// attributes' values if it is a start tag, read as rd says; -1: it runs
// to raw's end (a start tag's spans then as tagAttrs gives them); inside:
// raw ends in the text of an element that holds no tags.
func markupAt(raw []byte, i int, rd htmlReading) (next int, spans []attrSpan, inside bool) {
	rest := raw[i+1:]
	switch {
	case rd.textAt(raw, i):
		return i + 1, nil, false
	case bytes.HasPrefix(rest, []byte("!--")):
		return commentEnd(raw, i+4), nil, false
	case len(rest) > 0 && (rest[0] == '!' || rest[0] == '?'):
		return closeAfter(raw, i+2), nil, false
	case len(rest) > 1 && rest[0] == '/' && asciiLetter(rest[1]):
		end, _ := tagAttrs(raw, tagNameEnd(raw, i+2))
		return end, nil, false
	case len(rest) > 0 && rest[0] == '/':
		return closeAfter(raw, i+2), nil, false
	case len(rest) > 0 && asciiLetter(rest[0]):
		return startTag(raw, i, rd)
	}
	return i + 1, nil, false
}

// startTag: where the start tag at i ends, past the text of an element
// that holds no tags, and its upload attributes' values; -1: it runs to
// raw's end (its spans as tagAttrs gives them); inside: raw ends in that
// text, read as rd says: with scripting off a <noscript>'s text is markup,
// and every element's where rd.markup.
func startTag(raw []byte, i int, rd htmlReading) (int, []attrSpan, bool) {
	nameEnd := tagNameEnd(raw, i+1)
	end, spans := tagAttrs(raw, nameEnd)
	if end < 0 || rd.markup {
		return end, spans, false
	}
	name := asciiLower(raw[i+1 : nameEnd])
	if name == "plaintext" {
		return len(raw), spans, true
	}
	if rawTextElems[name] && (rd.scripting || name != "noscript") {
		e := rawTextEnd(raw, end, name)
		return e, spans, e == len(raw)
	}
	return end, spans, false
}

// rawTextElems: the elements whose text a browser reads as no tags up to
// their end tag (noscript only with scripting on).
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
	"src": {upload: true}, "href": {upload: true, href: true}, "poster": {upload: true},
	"srcset": {upload: true, srcset: true}, "xlink:href": {href: true},
}

// tagAttrs: where the tag whose attributes start at p ends (past its ">")
// and the values of its upload attributes; -1: it runs to raw's end, the
// spans then those of its finished attributes and its last one, where it
// is unfinished (a name or a value touching raw's end), cut.
func tagAttrs(raw []byte, p int) (int, []attrSpan) {
	var spans []attrSpan
	for {
		for p < len(raw) && (attrSpace(raw[p]) || raw[p] == '/') {
			p++
		}
		if p >= len(raw) {
			return -1, spans
		}
		if raw[p] == '>' {
			return p + 1, spans
		}
		nameStart := p
		p = attrNameEnd(raw, p+1) // a first "=" is the name's
		name := asciiLower(raw[nameStart:p])
		p = skipAttrSpace(raw, p)
		if p >= len(raw) {
			return -1, append(spans, attrSpan{attrStart: nameStart, attrEnd: len(raw), cut: true})
		}
		if raw[p] != '=' {
			continue
		}
		vs, ve, next := attrValue(raw, skipAttrSpace(raw, p+1))
		if next < 0 {
			return -1, append(spans, attrSpan{attrStart: nameStart, attrEnd: len(raw), cut: true})
		}
		if span, ok := linkAttrs[name]; ok && ve > vs {
			span.start, span.end, span.attrStart, span.attrEnd = vs, ve, nameStart, next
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
