// The fragment references of raw HTML, the page's own (defuseHTML).

package render

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
)

// fragRefs: raw with the fragment of every href's, xlink:href's and
// url()'s link "#user-content-…", as the page's ids are (idRE), where
// the link may name the page shown (refElsewhere): "#modal", but also
// "page#modal", "/spaces/x/page#modal" or "https://<host>/spaces/x/page#modal"
// on the page "page", which the browser reads as local; the renderer
// can't tell which page or host that is (a render shows in several
// places). A raw link to another page's heading then lands on
// #user-content-…, which js/util.js hashTarget resolves; one to another
// site's loses its anchor (a markdown link's keeps it).
//
// Like every rule of defuseHTML it reads no context (review6): each
// "href" a browser may take for an attribute name, of any element, in a
// quoted value, a comment or a CDATA section alike, and its value read
// from there as the browser would, its character references decoded
// (&#35;, &#32;#…). Over-rewriting what is only text fails closed.
//
// An href or url( whose name, "=" or value raw's end leaves open is
// renamed (data-defused-…): what is rendered next may go on with it
// (review7 R7-3). So is every one past a budget, a few times raw's
// length: values read anew from each "href" may overlap.
func fragRefs(raw []byte) []byte {
	f := fragScan{raw: raw, budget: 4*len(raw) + 1024}
	for _, m := range hrefNameRE.FindAllSubmatchIndex(raw, -1) {
		f.href(m[2], m[1])
	}
	for _, m := range urlRefRE.FindAllIndex(raw, -1) {
		f.url(m[0], m[1])
	}
	return f.apply()
}

// fragScan: fragRefs' reading of raw, and the edits it makes: each
// replaces raw[at:end] with text.
type fragScan struct {
	raw    []byte
	budget int
	edits  []fragEdit
}

type fragEdit struct {
	at, end int
	text    string
}

// href: the attribute whose name starts at name and ends at p.
func (f *fragScan) href(name, p int) {
	raw := f.raw
	p = skipAttrSpace(raw, p)
	if p < len(raw) && raw[p] != '=' {
		return
	}
	if p < len(raw) {
		p = skipAttrSpace(raw, p+1)
	}
	if p >= len(raw) {
		f.rename(name)
		return
	}
	stops := "\t\n\f\r >"
	if q := raw[p]; q == '"' || q == '\'' {
		stops, p = string(q), p+1
	}
	end := f.valueEnd(p, stops)
	if end < 0 {
		f.rename(name)
		return
	}
	f.frag(p, end, false)
}

// url: the url( from at to p; its link quoted in raw, or up to a ")"
// (a quote written as a reference, &quot;, is read by frag).
func (f *fragScan) url(at, p int) {
	raw := f.raw
	p = skipAttrSpace(raw, p)
	stops := `)"'<>`
	if p < len(raw) && (raw[p] == '"' || raw[p] == '\'') {
		stops, p = string(raw[p]), p+1
	}
	end := f.valueEnd(p, stops)
	if end < 0 {
		f.rename(at)
		return
	}
	f.frag(p, end, true)
}

// valueEnd: the first byte at or past p in stops; -1 where none is
// before raw's end or the budget is spent first.
func (f *fragScan) valueEnd(p int, stops string) int {
	n := min(len(f.raw)-p, max(f.budget, 0))
	j := bytes.IndexAny(f.raw[p:p+n], stops)
	if j < 0 {
		f.budget -= n + 1
		return -1
	}
	f.budget -= j
	return p + j
}

// frag: the link in raw[p:end], decoded as an attribute's value is; in a
// url(), past spaces and a quote written as a reference, up to its pair.
// Its first "#", as written, becomes "#user-content-" unless the link
// before it is elsewhere.
func (f *fragScan) frag(p, end int, css bool) {
	dec, at := decodeAttr(f.raw[p:end])
	s, e := 0, len(dec)
	if css {
		s = len(dec) - len(strings.TrimLeft(dec, "\t\n\f\r "))
		if s < e && (dec[s] == '"' || dec[s] == '\'') {
			if j := strings.IndexByte(dec[s+1:], dec[s]); j >= 0 {
				e = s + 1 + j
			}
			s++
		}
	}
	k := strings.IndexByte(dec[s:e], '#')
	if k < 0 || refElsewhere(dec[s:s+k]) {
		return
	}
	k += s
	f.edits = append(f.edits, fragEdit{p + at[k], p + at[k+1], "#user-content-"})
}

func (f *fragScan) rename(at int) {
	f.edits = append(f.edits, fragEdit{at, at, "data-defused-"})
}

// apply: raw with the edits made, by position; of two at one place (an
// href's value holding a url(), the same "#") the first only.
func (f *fragScan) apply() []byte {
	if len(f.edits) == 0 {
		return f.raw
	}
	slices.SortStableFunc(f.edits, func(a, b fragEdit) int { return a.at - b.at })
	var out []byte
	last := 0
	for _, e := range f.edits {
		if e.at < last {
			continue
		}
		out = append(append(out, f.raw[last:e.at]...), e.text...)
		last = e.end
	}
	return append(out, f.raw[last:]...)
}

// refElsewhere: whether link, a link up to its fragment as written
// (decoded), never names the page shown: an upload's /uploads/ URL (as
// Env.Uploads resolves one, an author's own alike) with no "." or ".."
// part, which the browser would walk out of /uploads/. Any other may,
// another host's too (scheme://, //: the page's own host is unknown
// here). Read as the URL parser reads it: tabs and line breaks dropped,
// spaces and control characters at its start stripped.
func refElsewhere(link string) bool {
	link = strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(link)
	link = strings.TrimLeftFunc(link, func(r rune) bool { return r <= ' ' })
	path, _, _ := strings.Cut(link, "?")
	if !uploadPathRE.MatchString(path) {
		return false
	}
	for part := range strings.SplitSeq(path, "/") {
		if part = strings.ReplaceAll(strings.ToLower(part), "%2e", "."); part == "." || part == ".." {
			return false
		}
	}
	return true
}

var uploadPathRE = regexp.MustCompile(`^/uploads/[A-Za-z0-9_.~%/-]+$`)
