// The relative links to uploads of a page that moves (design 6a, Moves):
// found as the render reads them (relativeUploadRefs), each resolved
// with the page's old path (ResolveUpload) and written for its new one,
// in the one pass that re-points what a moved page shows of the uploads
// (TakenText): a link names the same file after the move, or the copy
// the move takes along, never a file of the same name where the page is
// now. rebaseLinks leaves these links to it (uploadHrefLeft).

package pages

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
)

// relUploadRef: a link in a page's text that may be a relative one to an
// upload: the bytes it is written in (start, end), the link they hold as
// the render resolves it (link: a markdown destination as written,
// escapes and all; an HTML attribute's value decoded), and whether it is
// in an HTML attribute (a srcset's or not), where what replaces it is
// escaped (attrHref); unshown: a srcset's a browser drops
// (render.AttrLink.Unshown); escapes: a markdown destination whose
// escapes and character references the render reads (parseLinkedUpload),
// not one with spaces, which it encodes as written (EncodeUploadLinks).
type relUploadRef struct {
	start, end            int
	link                  string
	html, srcset, unshown bool
	escapes               bool
}

// relativeUploadRefs: every link in masked (a page's text, code masked)
// the render may resolve as a relative link to an upload (Env.Uploads),
// in order: each markdown link's or image's destination and each
// reference definition's (mdRefs: from every "](" and "]:" closed as a
// link's, which finds more than goldmark takes for one, never less) and each one in
// raw HTML (render.AttrLinks) but a srcset's a browser drops. What is
// found besides links is text that
// is re-pointed only where it resolves as an upload all the same. A
// relative link written with spaces in the file's name (SpacedUploadRE,
// which the render encodes: EncodeUploadLinks) is its whole target, not
// the destination up to its first space (place.SpacedUploadLinks: one
// the text around it can't tell where exists says its file is there).
func relativeUploadRefs(masked string, exists func(target string) bool) []relUploadRef {
	refs, _ := mdRefs(masked, exists, nil)
	return sortedRefs(slices.DeleteFunc(append(refs, attrRefs(masked, false)...), func(r relUploadRef) bool {
		return r.unshown || r.overlong()
	}))
}

// maxUploadLink: the most bytes of a link's path that is still read as an
// upload's: no file system's path is longer. Links that nest each hold
// all that follows them, which is never read through for every one.
const maxUploadLink = 4096

// overlong: whether the link's path, what is before a ?query or a
// #fragment, is longer than any file's (maxUploadLink).
func (r relUploadRef) overlong() bool {
	return len(r.link) > maxUploadLink && !strings.ContainsAny(r.link[:maxUploadLink], "?#")
}

// linkRefs: the links in masked that walkLinks hands, relative or not: a "](" or "]:" only where it opens a link's
// destination (linkOpeners.link), never more than the render takes,
// every raw-HTML link a browser opens, each
// autolink's URL and each bare URL the render links, not in a link's
// text (render.LinkifiedURLs).
func linkRefs(masked string, exists func(target string) bool) []relUploadRef {
	var opens linkOpeners
	refs, _ := mdRefs(masked, exists, &opens)
	refs = append(refs, attrRefs(masked, true)...)
	return sortedRefs(append(refs, urlRefs(masked, &opens)...))
}

// sortedRefs: refs in the order they come in the text.
func sortedRefs(refs []relUploadRef) []relUploadRef {
	slices.SortStableFunc(refs, func(a, b relUploadRef) int { return a.start - b.start })
	return refs
}

// mdRefs: the markdown destinations in masked, in order: after each "]("
// whose link is closed (linkCloses: "[docs](tan" is words) and each "]:"
// whose definition ends (defEnds; but with no opens only where a title on
// its line is closed: defTitleCloses), an upload's written with spaces in its
// name whole (spacedTargets); with opens (linkRefs) only where a link
// opens too. dead: the first words of those that aren't closed so
// ("[d](/uploads/dev/My Deck.pdf)", which the page shows no link for),
// which name nothing; a "]:" that is none of a definition's and a task
// box's ("- [x]: … done") are words as any other.
func mdRefs(masked string, exists func(target string) bool, opens *linkOpeners) (refs []relUploadRef, dead [][2]int) {
	spaced, w := spacedTargets(masked, exists), newMdWalk(masked)
	for i := 0; i+1 < len(masked); i++ {
		if masked[i] != ']' || masked[i+1] != '(' && masked[i+1] != ':' {
			continue
		}
		at, closed, unclosed := w.mdTarget(i, spaced, opens)
		if closed {
			_, whole := spaced[i]
			refs = append(refs, relUploadRef{start: at[0], end: at[1], link: masked[at[0]:at[1]], escapes: !whole})
		} else if unclosed {
			dead = append(dead, at)
		}
	}
	return refs, dead
}

// mdTarget: the destination after the "](" or "]:" at i, as mdRefs reads
// it (spaced: spacedTargets'): where it is, and whether its link or
// definition is closed or, being one's, isn't; neither: none there.
func (w *mdWalk) mdTarget(i int, spaced map[int][2]int, opens *linkOpeners) (at [2]int, closed, unclosed bool) {
	inline := w.s[i+1] == '('
	whole, isWhole := spaced[i]
	start, end, ok := w.destination(i + 2)
	closed = isWhole || !inline || w.linkCloses(i, end, ok)
	if opens != nil && (!closed || !opens.opens(w, i)) {
		return at, false, false // words, which end no link before them
	}
	if isWhole {
		return whole, true, false
	}
	if !inline {
		closed = w.defCloses(end, opens == nil)
	}
	return [2]int{start, end}, ok && closed, ok && !closed && (inline || w.refDefLabel(i) && !w.taskBox(i))
}

// attrRefs: the links in masked's raw HTML, their values decoded: those
// the render may resolve (render.AttrLinks), or with every each one a
// browser opens (render.EveryAttrLink).
func attrRefs(masked string, every bool) []relUploadRef {
	attrLinks := render.AttrLinks
	if every {
		attrLinks = render.EveryAttrLink
	}
	var refs []relUploadRef
	for _, a := range attrLinks([]byte(masked)) {
		refs = append(refs, relUploadRef{start: a.Start, end: a.End, link: a.Link, html: true, srcset: a.Srcset, unshown: a.Unshown})
	}
	return refs
}

// spacedTargets: the span of each target of masked with a space in its
// upload's name (place.SpacedUploadLinks), by where its "](" is.
func spacedTargets(masked string, exists func(target string) bool) map[int][2]int {
	spaced := map[int][2]int{}
	for _, l := range place.SpacedUploadLinks(masked, exists) {
		if strings.Contains(masked[l.Start:l.End], " ") {
			spaced[l.Open] = [2]int{l.Start, l.End}
		}
	}
	return spaced
}

// linkOpeners: linkRefs' reading of the "](" and "]:" in a text, in
// order: inactive, where the last link (not an image) found opens; a "["
// before it opens none (CommonMark: no link holds a link); labels, the
// spans of the links' and images' texts found.
type linkOpeners struct {
	inactive int
	labels   [][2]int
}

// inLabel: whether i is in a link's or image's text opens found.
func (o *linkOpeners) inLabel(i int) bool {
	return slices.ContainsFunc(o.labels, func(l [2]int) bool { return l[0] < i && i < l[1] })
}

// urlRefs: linkRefs' refs to the URLs of masked's autolinks and of
// the bare URLs the render links, but those in a link's text opens found.
func urlRefs(masked string, opens *linkOpeners) []relUploadRef {
	var refs []relUploadRef
	for _, u := range append(autolinks(masked), render.LinkifiedURLs(masked)...) {
		if !opens.inLabel(u[0]) {
			refs = append(refs, relUploadRef{start: u[0], end: u[1], link: masked[u[0]:u[1]]})
		}
	}
	return refs
}

// autolinks: the spans of the URLs in s's autolinks ("<scheme:…>", as
// CommonMark reads one; the "<" not escaped).
func autolinks(s string) [][2]int {
	var out [][2]int
	for i := 0; i < len(s); i++ {
		if s[i] != '<' || escapedAt(s, i) {
			continue
		}
		j := i + 1 + autolinkScheme(s[i+1:])
		if j == i+1 || j >= len(s) || s[j] != ':' {
			continue
		}
		k := j + 1
		for k < len(s) && s[k] > ' ' && s[k] != '<' && s[k] != '>' && s[k] != 0x7f {
			k++
		}
		if k < len(s) && s[k] == '>' {
			out = append(out, [2]int{i + 1, k})
			i = k
		}
	}
	return out
}

// autolinkScheme: how long the scheme is that s starts with (a letter,
// then letters, digits, "+", "." or "-", 2 to 32 in all); 0: none.
func autolinkScheme(s string) int {
	n := 0
	for n < len(s) && n <= 32 && (asciiAlnum(s[n]) && (n > 0 || s[n] > '9') || n > 0 && strings.IndexByte("+.-", s[n]) >= 0) {
		n++
	}
	if n < 2 || n > 32 {
		return 0
	}
	return n
}

// asciiAlnum: an ASCII letter or digit.
func asciiAlnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// opens: whether the "](" or "]:" at i in w (code masked; asked in order)
// opens a destination the render takes: a "](" whose "]" closes a link's
// or image's text, from the nearest "[" before it on its paragraph not
// matched by a "]" (neither escaped by an odd run of backslashes: \[a](x)
// and [b\](x) are words), not a footnote's "[^" nor a wikilink's "[[";
// a "]:" ending a reference definition's label (refDefLabel).
func (o *linkOpeners) opens(w *mdWalk, i int) bool {
	s := w.s
	if escapedAt(s, i) {
		return false
	}
	if s[i+1] == ':' {
		return w.refDefLabel(i)
	}
	j := w.opener(i)
	if j < 0 || j < o.inactive || s[j+1] == '^' || s[j+1] == '[' && s[i-1] == ']' {
		return false // a footnote's [^1], a wikilink's [[x]]
	}
	if j == 0 || s[j-1] != '!' || escapedAt(s, j-1) {
		o.inactive = j
	}
	o.labels = append(o.labels, [2]int{j, i})
	return true
}

// blankLineRE: a line with nothing in it (a quote's ">" aside), which ends
// a paragraph and so any link begun in it.
var blankLineRE = regexp.MustCompile(`\n[ \t\r>]*\n`)

// linkTitleEnd: past the title that opens at p in s with a quote or a
// "(", which a "(" in it ends unread; len(s) and false where nothing
// closes it.
func linkTitleEnd(s string, p int) (end int, closed bool) {
	closer := s[p]
	if closer == '(' {
		closer = ')'
	}
	for i := p + 1; i < len(s); i++ {
		switch {
		case s[i] == '\\' && i+1 < len(s) && mdPunct(s[i+1]):
			i++
		case s[i] == closer:
			return i + 1, true
		case s[i] == s[p]:
			return len(s), false
		}
	}
	return len(s), false
}

// defEnds: what follows a reference definition's destination ending at
// end in s ends it, as CommonMark reads one: the line's end, or a title
// opening ("[x]: done today" is words); past its ">" where it is in angle
// brackets (a destination read ends before it: no plain destination ends
// before a ">", which it takes along).
func defEnds(s string, end int) bool {
	if end < len(s) && s[end] == '>' {
		end++
	}
	rest := strings.TrimLeft(s[end:], " \t")
	return rest == "" || strings.IndexByte("\r\n\"'(", rest[0]) >= 0
}

// defTitleCloses: whether the title after the reference definition's
// destination ending at end in s, on its line, is closed with nothing
// after it on the line it ends on, before any blank line, or none begins
// there; otherwise the page shows no definition ("[d]: Report (1).pdf")
// and its first word is no destination.
func defTitleCloses(s string, end int) bool {
	if end < len(s) && s[end] == '>' {
		end++
	}
	p := len(s) - len(strings.TrimLeft(s[end:], " \t"))
	if p == len(s) || s[p] == '\r' || s[p] == '\n' {
		return true // a title on the next line that isn't closed leaves it one
	}
	after, closed := linkTitleEnd(s, p)
	rest := strings.TrimLeft(s[after:], " \t")
	return closed && (rest == "" || rest[0] == '\r' || rest[0] == '\n') && !blankLineRE.MatchString(s[p:after])
}

// listMarker: the length of the list item's marker line starts with ("-",
// "*", "+", or up to 9 digits and "." or ")"), followed by a space; 0
// where it starts with none.
func listMarker(line string) int {
	n := 0
	for n < len(line) && n < 9 && line[n] >= '0' && line[n] <= '9' {
		n++
	}
	switch {
	case n > 0 && n < len(line) && (line[n] == '.' || line[n] == ')'):
		n++
	case n == 0 && line != "" && strings.IndexByte("-*+", line[0]) >= 0:
		n = 1
	default:
		return 0
	}
	if n < len(line) && line[n] == ' ' {
		return n + 1
	}
	return 0
}

// escapedAt: whether the byte at i in s follows an odd run of backslashes.
func escapedAt(s string, i int) bool {
	return (i-len(strings.TrimRight(s[:i], `\`)))%2 == 1
}

// skipMdSpace: past the spaces and line ends from p in s, and a quote's
// ">" at the start of each next line.
func skipMdSpace(s string, p int) int {
	for p < len(s) && mdSpace(s[p]) {
		p++
		if s[p-1] == '\n' {
			for p < len(s) && (s[p] == ' ' || s[p] == '\t' || s[p] == '>') {
				p++
			}
		}
	}
	return p
}

// mdSpace: what goldmark takes for a space (util.IsSpace).
func mdSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

// mdPunct: ASCII punctuation, which a backslash escapes (util.IsPunct).
func mdPunct(c byte) bool {
	return c >= '!' && c <= '/' || c >= ':' && c <= '@' || c >= '[' && c <= '`' || c >= '{' && c <= '~'
}

// uploadsPlace: the place whose uploads p's pages link to: the main
// space's for the wiki's guide (UploadPlace), p's own else.
func uploadsPlace(p place.Place) place.Place {
	if p.WikiGuide() {
		return place.Everyone()
	}
	return p
}

// uploadKey: the key a file of p's uploads is known by in a plan's names
// (UploadPlan.names): the place's folder as an address names it and the
// file, as uploadLinks and uploadRefs spell it; ok false for a place no
// address names (no one's), whose files no plan takes.
func uploadKey(p place.Place, file string) (string, bool) {
	folder, ok := uploadsPlace(p).AddressFolder()
	return folder + "/" + file, ok
}

// movedUploadHref: how a relative link to name, a file of from's uploads
// written as link on a page moving to newSlug in to, is written there: to
// the copy the move takes along (copies: the page's, by uploadKey) or, in
// the same place, to the file itself, relative from the new path (link as
// written where it reaches that file from there too); to a file the page
// leaves behind (a move into no one's place, or of a name no file has),
// its absolute /uploads/… address where every
// reader of to sees from (seen), so the link never names a file of the
// same name where the page is now, and otherwise link as written (leading
// nowhere, or to a file of to its readers see), as the address would name
// a space they may not. What follows the file's name (a ?query, a
// #fragment) is kept. ok false: none can be written.
func movedUploadHref(copies map[string]string, newSlug string, from, to place.Place, seen bool, name, link string) (string, bool) {
	keep := ""
	if i := strings.IndexAny(link, "?#"); i >= 0 {
		keep = link[i:]
	}
	target, relative := name, uploadsPlace(from) == uploadsPlace(to)
	if key, ok := uploadKey(from, name); ok {
		if copied, ok := copies[key]; ok {
			target, relative = copied, true
		}
	}
	if relative {
		if n, ok := pagefiles.ResolveUploadIn(to, newSlug, link); ok && n == target {
			return link, true
		}
		if h, ok := pagefiles.UploadHref(to, newSlug, target); ok {
			return h + keep, true
		}
		if target != name {
			return "", false // a copy: its address alone names it, built from to
		}
	}
	if !seen {
		return link, true
	}
	u := pagefiles.UploadAddressURL(from, name)
	return u + keep, u != ""
}

// attrHref: href, a link to an upload written into a raw-HTML attribute
// (a srcset's or not: UploadRef.HTML, .Srcset), escaped for its value as
// the render escapes what it writes there (render.SafeUploadURL); where
// that refuses it,
// the same address with what follows its name dropped, then with its
// last byte percent-encoded (an end "-", "/id", "ping" or "srcdoc" the
// render won't write; ResolveUpload and the routes decode it). ok false:
// none of them can be written.
func attrHref(href string, srcset bool) (string, bool) {
	if esc, ok := render.SafeUploadURL(href, srcset); ok {
		return esc, true
	}
	if i := strings.IndexAny(href, "?#"); i >= 0 {
		href = href[:i]
		if esc, ok := render.SafeUploadURL(href, srcset); ok {
			return esc, true
		}
	}
	if href == "" || href[len(href)-1] == '/' {
		return "", false
	}
	return render.SafeUploadURL(href[:len(href)-1]+fmt.Sprintf("%%%02X", href[len(href)-1]), srcset)
}

// uploadHrefLeft: whether rebaseLinks leaves href, a markdown link's on
// the page source to target, as written: a relative link to
// an upload of source's place (ResolveUpload), which TakenText re-points
// in the move's same pass, or one into an uploads' folder that resolves
// to none, which stays as written (never rebased through the clamp).
func uploadHrefLeft(from place.Place, source, href, target string) bool {
	if _, ok := pagefiles.ResolveUploadIn(from, source, href); ok {
		return true
	}
	return target != "" && path.Base(path.Dir(target)) == "_assets"
}
