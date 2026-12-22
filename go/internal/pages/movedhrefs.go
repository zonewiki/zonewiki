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
// escaped (AttrHref); unshown: a srcset's a browser drops
// (render.AttrLink.Unshown).
type relUploadRef struct {
	start, end            int
	link                  string
	html, srcset, unshown bool
}

// relativeUploadRefs: every link in masked (a page's text, code masked)
// the render may resolve as a relative link to an upload (Env.Uploads),
// in order: each markdown link's or image's destination and each
// reference definition's (mdRefs: from every "](" and "]:" closed as a
// link's, which finds more than goldmark takes for one, never less) and each one in
// raw HTML (render.AttrLinks). What is found besides links is text that
// is re-pointed only where it resolves as an upload all the same. A
// relative link written with spaces in the file's name (SpacedUploadRE,
// which the render encodes: EncodeUploadLinks) is its whole target, not
// the destination up to its first space (place.SpacedUploadLinks: one
// the text around it can't tell where exists says its file is there).
func relativeUploadRefs(masked string, exists func(target string) bool) []relUploadRef {
	refs, _ := mdRefs(masked, exists, nil)
	return sortedRefs(append(refs, attrRefs(masked, false)...))
}

// formatLinkRefs: the format's own reading of the links (design-6c,
// section 3), relative or not: a "](" or "]:" only where it opens a link's
// destination (formatOpeners.link), never more than the render takes,
// every raw-HTML link a browser opens, each
// autolink's URL and each bare URL the render links, not in a link's
// text (render.LinkifiedURLs).
func formatLinkRefs(masked string, exists func(target string) bool) []relUploadRef {
	var opens formatOpeners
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
// whose definition ends (defEnds), an upload's written with spaces in its
// name whole (spacedTargets); with opens (the format) only where a link
// opens too. dead: the first words of those that aren't closed so
// ("[d](/uploads/dev/My Deck.pdf)", which the page shows no link for),
// which name nothing; a task box's words ("- [x]: … done") are none.
func mdRefs(masked string, exists func(target string) bool, opens *formatOpeners) (refs []relUploadRef, dead [][2]int) {
	spaced := spacedTargets(masked, exists)
	for i := 0; i+1 < len(masked); i++ {
		if masked[i] != ']' || masked[i+1] != '(' && masked[i+1] != ':' {
			continue
		}
		t, whole := spaced[i]
		if opens != nil && !opens.link(masked, i, whole) {
			continue
		}
		if whole {
			refs = append(refs, relUploadRef{start: t[0], end: t[1], link: masked[t[0]:t[1]]})
			continue
		}
		start, end, ok := mdDestination(masked, i+2)
		if !ok {
			continue
		}
		if closed, words := destinationCloses(masked, i, end); closed {
			refs = append(refs, relUploadRef{start: start, end: end, link: masked[start:end]})
		} else if !words {
			dead = append(dead, [2]int{start, end})
		}
	}
	return refs, dead
}

// destinationCloses: whether the destination ending at end after the "]("
// or "]:" at i in s is closed as its link's or its definition's; words:
// not closed, the "]:" is none of a definition's, so what follows it is
// words as any other.
func destinationCloses(s string, i, end int) (closed, words bool) {
	if s[i+1] == '(' {
		return linkCloses(s, i), false
	}
	return defEnds(s, end), !refDefLabel(s, i) || taskBox(s, i)
}

// taskBox: whether the "]" at i in s, a definition's label's end
// (refDefLabel), closes a list item's ticked box ("- [x]").
func taskBox(s string, i int) bool {
	line := strings.TrimLeft(s[strings.LastIndexByte(s[:i], '\n')+1:i], " >")
	n := listMarker(line)
	return n > 0 && strings.EqualFold(strings.TrimLeft(line[n:], " "), "[x")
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
		refs = append(refs, relUploadRef{a.Start, a.End, a.Link, true, a.Srcset, a.Unshown})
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

// formatOpeners: the format's reading of the "](" and "]:" in a text, in
// order: inactive, where the last link (not an image) found opens; a "["
// before it opens none (CommonMark: no link holds a link); labels, the
// spans of the links' and images' texts found.
type formatOpeners struct {
	inactive int
	labels   [][2]int
}

// inLabel: whether i is in a link's or image's text opens found.
func (o *formatOpeners) inLabel(i int) bool {
	return slices.ContainsFunc(o.labels, func(l [2]int) bool { return l[0] < i && i < l[1] })
}

// urlRefs: the format's refs to the URLs of masked's autolinks and of
// the bare URLs the render links, but those in a link's text opens found.
func urlRefs(masked string, opens *formatOpeners) []relUploadRef {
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

// link: whether the "](" or "]:" at i in s is of a link: its end there
// (linkCloses; spaced: its target was read whole, to its ")") and its
// start (opens, asked only of a closed one: words end no link before them).
func (o *formatOpeners) link(s string, i int, spaced bool) bool {
	return (spaced || linkCloses(s, i)) && o.opens(s, i)
}

// opens: whether the "](" or "]:" at i in s (code masked; asked in order)
// opens a destination the render takes: a "](" whose "]" closes a link's
// or image's text, from the nearest "[" before it on its paragraph not
// matched by a "]" (neither escaped by an odd run of backslashes: \[a](x)
// and [b\](x) are words), not a footnote's "[^" nor a wikilink's "[[";
// a "]:" ending a reference definition's label (refDefLabel).
func (o *formatOpeners) opens(s string, i int) bool {
	if escapedAt(s, i) {
		return false
	}
	if s[i+1] == ':' {
		return refDefLabel(s, i)
	}
	j := linkOpener(s, i)
	if j < 0 || j < o.inactive || s[j+1] == '^' || s[j+1] == '[' && s[i-1] == ']' {
		return false // a footnote's [^1], a wikilink's [[x]]
	}
	if j == 0 || s[j-1] != '!' || escapedAt(s, j-1) {
		o.inactive = j
	}
	o.labels = append(o.labels, [2]int{j, i})
	return true
}

// refDefLabel: whether the "]" at i in s ends a reference definition's
// label: "[" at its line's start, after up to 3 spaces (and a quote's
// ">"s or a list item's marker, each with up to 3 spaces after it: a
// definition in a list item is one too, the render having no task boxes),
// the label not blank, no "[" or "]" in it unescaped, not a footnote's
// ("[^").
func refDefLabel(s string, i int) bool {
	line := s[strings.LastIndexByte(s[:i], '\n')+1 : i]
	for {
		t := strings.TrimLeft(line, " ")
		if len(line)-len(t) > 3 {
			return false
		}
		line = t
		if strings.HasPrefix(line, ">") {
			line = line[1:]
		} else if n := listMarker(line); n > 0 {
			line = line[n:]
		} else {
			break
		}
	}
	if !strings.HasPrefix(line, "[") || strings.HasPrefix(line, "[^") || strings.TrimSpace(line[1:]) == "" {
		return false
	}
	for k := 1; k < len(line); k++ {
		if (line[k] == '[' || line[k] == ']') && !escapedAt(line, k) {
			return false
		}
	}
	return true
}

// blankLineRE: a line with nothing in it (a quote's ">" aside), which ends
// a paragraph and so any link begun in it.
var blankLineRE = regexp.MustCompile(`\n[ \t\r>]*\n`)

// linkCloses: whether the link whose "](" is at i in s ends as goldmark's
// parseLink reads one: a ")" after its destination and a title, either
// of them there or not, in the same paragraph. True for a "]:", whose
// end defEnds judges.
func linkCloses(s string, i int) bool {
	if s[i+1] == ':' {
		return true
	}
	p := i + 2
	if _, end, ok := mdDestination(s, p); ok {
		p = end
		if p < len(s) && s[p] == '>' {
			p++ // an angle destination's; a plain one takes a ">" along
		}
	}
	p = skipMdSpace(s, p)
	if p < len(s) && strings.IndexByte("\"'(", s[p]) >= 0 {
		p = skipMdSpace(s, linkTitleEnd(s, p))
	}
	return p < len(s) && s[p] == ')' && !blankLineRE.MatchString(s[i:p])
}

// linkTitleEnd: past the title that opens at p in s with a quote or a
// "(", which a "(" in it ends unread; len(s) where nothing closes it.
func linkTitleEnd(s string, p int) int {
	closer := s[p]
	if closer == '(' {
		closer = ')'
	}
	for i := p + 1; i < len(s); i++ {
		switch {
		case s[i] == '\\' && i+1 < len(s) && mdPunct(s[i+1]):
			i++
		case s[i] == closer:
			return i + 1
		case s[i] == s[p]:
			return len(s)
		}
	}
	return len(s)
}

// defEnds: what follows a reference definition's destination ending at
// end in s ends it, as CommonMark reads one: the line's end, or a title
// opening ("[x]: done today" is words); past its ">" where it is in angle
// brackets (mdDestination ends one before it: no plain destination ends
// before a ">", which it takes along).
func defEnds(s string, end int) bool {
	if end < len(s) && s[end] == '>' {
		end++
	}
	rest := strings.TrimLeft(s[end:], " \t")
	return rest == "" || strings.IndexByte("\r\n\"'(", rest[0]) >= 0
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

// linkOpener: where the "[" is that the "]" at i closes (as opens reads
// it), searched back to the paragraph's start; -1: none.
func linkOpener(s string, i int) int {
	depth := 0
	for j := i - 1; j >= 0; j-- {
		switch c := s[j]; {
		case c == '\n' && strings.TrimLeft(s[strings.LastIndexByte(s[:j], '\n')+1:j], " \t") == "":
			return -1 // a blank line before j's line: another paragraph
		case (c == ']' || c == '[') && escapedAt(s, j):
		case c == ']':
			depth++
		case c == '[' && depth > 0:
			depth--
		case c == '[':
			return j
		}
	}
	return -1
}

// escapedAt: whether the byte at i in s follows an odd run of backslashes.
func escapedAt(s string, i int) bool {
	return (i-len(strings.TrimRight(s[:i], `\`)))%2 == 1
}

// mdDestination: the destination that follows p (just past a "](" or a
// "]:") as goldmark's parseLinkDestination reads it, escapes kept, as the
// render resolves it: past spaces and line ends (and a quote's ">" on the
// next line), the text in "<…>" on one line, else a run up to a space or
// a ")" that closes none opened in it, a backslash before ASCII
// punctuation taking that character along. ok false: none there.
func mdDestination(s string, p int) (start, end int, ok bool) {
	p = skipMdSpace(s, p)
	if p < len(s) && s[p] == '<' {
		return angleDestination(s, p)
	}
	end = bareDestinationEnd(s, p)
	return p, end, end > p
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

// angleDestination: the destination in "<…>" at p, on its line; ok
// false where no ">" closes it there, or it is empty.
func angleDestination(s string, p int) (start, end int, ok bool) {
	for i := p + 1; i < len(s) && s[i] != '\n'; i++ {
		switch {
		case s[i] == '\\' && i+1 < len(s) && mdPunct(s[i+1]):
			i++
		case s[i] == '>':
			return p + 1, i, i > p+1
		}
	}
	return 0, 0, false
}

// bareDestinationEnd: where the destination without "<" from p ends.
func bareDestinationEnd(s string, p int) int {
	opened, i := 0, p
loop:
	for ; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\' && i+1 < len(s) && mdPunct(s[i+1]):
			i++
		case c == '(':
			opened++
		case c == ')':
			if opened--; opened < 0 {
				break loop
			}
		case mdSpace(c):
			break loop
		}
	}
	return min(i, len(s))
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
// file, as uploadLinks and UploadRefs spell it; ok false for a place no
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
// leaves behind (a move to a place of the same people, into no one's, or
// of a name no file has), its absolute /uploads/… address where every
// reader of to sees from (seen), so the link never names a file of the
// same name where the page is now, and otherwise link as written (leading
// nowhere, or to a file of to its readers see), as the address would name
// a space they may not. What follows the file's name (a ?query, a
// #fragment) is kept. ok false: none can be written.
func movedUploadHref(l place.StoreLayout, copies map[string]string, newSlug string, from, to place.Place, seen bool, name, link string) (string, bool) {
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
		if n, ok := pagefiles.ResolveUploadIn(l, to, newSlug, link); ok && n == target {
			return link, true
		}
		if h, ok := pagefiles.UploadHref(l, to, newSlug, target); ok {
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

// AttrHref: href, a link to an upload written into a raw-HTML attribute
// (a srcset's or not: UploadRef.HTML, .Srcset), escaped for its value as
// the render escapes what it writes there (render.SafeUploadURL); where
// that refuses it,
// the same address with what follows its name dropped, then with its
// last byte percent-encoded (an end "-", "/id", "ping" or "srcdoc" the
// render won't write; ResolveUpload and the routes decode it). ok false:
// none of them can be written.
func AttrHref(href string, srcset bool) (string, bool) {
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
// the page source to target (LinkTarget), as written: a relative link to
// an upload of source's place (ResolveUpload), which TakenText re-points
// in the move's same pass, or one into an uploads' folder that resolves
// to none, which stays as written (never rebased through the clamp).
func uploadHrefLeft(l place.StoreLayout, from place.Place, source, href, target string) bool {
	if _, ok := pagefiles.ResolveUploadIn(l, from, source, href); ok {
		return true
	}
	return target != "" && path.Base(path.Dir(target)) == "_assets"
}
