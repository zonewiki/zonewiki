// A finished render made fit for strangers, readers with a share link and
// no account: read as a browser reads it and written anew from a list of
// what may be in it (tags, attributes, the styles' functions), so what
// isn't on the list is gone, and what is has one reading. Each address in
// it is asked for, each text and value read for names it may not say. It is
// the last gate, after which nothing is trusted: the text it was made from
// was cleaned before (pages' shareText), but told code from words in
// another way than the render.
//
// strangerstags.go has the tags as a browser reads them, strangerslists.go
// the lists and the styles.

package render

import (
	"bytes"
	gohtml "html"
	"net/url"
	"slices"
	"strings"

	"zonewiki/internal/mdtext"
)

// AnotherPage: what Env.Wikilink gives for a link its reader may not
// follow, words and all.
const AnotherPage = `<span class="another-page">` + mdtext.AnotherPage + `</span>`

// unopened: what an address of UnopenedTarget starts with.
const unopened = "unopened:"

// UnopenedTarget: what Env.Uploads gives for a target that its reader may
// not open: an address of nothing that Clean, which leaves it out, can still
// tell from the link's words (mdtext.SaysTarget). Its "/" at the end keeps an
// HTML file's from being taken for one, whose name would be made a label.
func UnopenedTarget(target string) string { return unopened + url.PathEscape(target) + "/" }

// anImage: the words where a picture isn't the stranger's to see. Never its
// alt text: that is often the file's name, put there with the upload.
const anImage = "(an image)"

// Strangers: what a render may hold for them, each decided by who calls.
type Strangers struct {
	// Link: the address a link to target gets; ok false: its words alone.
	Link func(target string) (addr string, ok bool)
	// Load: the same for what the page loads by itself: a picture, a film,
	// a frame's file, a style's url().
	Load func(target string) (addr string, ok bool)
	// Words: text with what it may not name taken out; code isn't asked.
	Words func(text string) string
	// Drawn: the same for math's and a diagram's source, of which the
	// browser shows a drawing: a "[[" in it is its own, an address isn't.
	Drawn func(text string) string
}

// Clean: rendered, a whole render, fit for strangers, and its ## and ###
// headings, whose labels are cleaned with it (Env.TOC's are not). rendered
// is all of the page that its links' "#part" may lead to: a link to a part
// that isn't in it opens nothing, and a wikilink to one is AnotherPage, as
// it may be named after what a heading no longer says. Leaving one out can
// change a heading and so its id, so it is read again until none is new.
func (s Strangers) Clean(rendered string) (string, []TOCEntry) {
	dead := map[string]bool{}
	for round := 0; ; round++ {
		w := &strangerWalk{Strangers: s, dead: dead, noParts: round == maxPartRounds, ids: map[string]bool{}, parts: map[string]bool{}}
		w.walk(rendered)
		found := false
		for part := range w.parts {
			if !w.has(part) {
				found, dead[part] = true, true
			}
		}
		if !found {
			return string(w.out), w.toc
		}
	}
}

// maxPartRounds: how often a render is read for links to parts it hasn't.
// After that none of them opens anything.
const maxPartRounds = 10

// has: whether what was written has the part a "#part" names, as a browser
// or the page's own script finds it (hashTarget in js/util.js).
func (w *strangerWalk) has(part string) bool {
	if plain, err := url.PathUnescape(part); err == nil {
		part = plain
	}
	return part == "" || part == "top" || w.ids[part] || w.ids["user-content-"+part]
}

// walk: rendered, written anew into out.
func (w *strangerWalk) walk(rendered string) {
	raw := []byte(rendered)
	for at := 0; at >= 0 && at < len(raw); {
		n := markupIn(raw[at:])
		if n < 0 {
			w.ahead = nil
			w.text(string(raw[at:]))
			break
		}
		w.ahead = raw[at+n:]
		w.text(string(raw[at : at+n]))
		at = w.markup(raw, at+n)
	}
}

// strangerWalk: a render on its way through Clean.
type strangerWalk struct {
	Strangers
	out  []byte
	toc  []TOCEntry
	code codeKind // what the text up to the next tag is, where it isn't words
	// cut: the text so far ended in an address taken out, whose rest may
	// follow an inline tag (a link ends at a "ü", emphasis at a "*").
	cut  bool
	head *strangerHeading // the heading it is in; nil: none
	// target: the "(…)" of a link that was shown as text, which it is in.
	target openTarget
	// link: it is in a "[[…" left as text, which a tag cut, up to its "]]".
	link bool
	// ahead: what follows the text that is read.
	ahead []byte
	// gone: it is in a wikilink that was left out, up to its end.
	gone bool
	// ids: of what was written. parts: the "#part"s links were given; dead:
	// those known to lead nowhere; noParts: none is given any more.
	ids, parts, dead map[string]bool
	noParts          bool
}

// codeKind: what a text between tags is.
type codeKind int

const (
	noCode      codeKind = iota // words
	shownCode                   // code, shown as it is written
	mathCode                    // TeX, drawn by the browser
	diagramCode                 // Mermaid's, too
)

// strangerHeading: a heading on its way: its start tag, and where in the
// output that is.
type strangerHeading struct {
	tag     htmlTag
	start   int // of the start tag
	end     int // past it
	level   int
	label   []byte
	words   []byte // its text, as its id is made of it (headingTitle)
	unnamed bool   // in a part that its id leaves out: a footnote's number
}

// markupIn: where in raw the first "<" is that begins a tag or a comment to a
// browser; -1: nowhere. Any other is a character of the text.
func markupIn(raw []byte) int {
	for at := 0; ; at++ {
		n := bytes.IndexByte(raw[at:], '<')
		if n < 0 || at+n+1 == len(raw) {
			return -1
		}
		at += n
		if next := raw[at+1]; asciiLetter(next) || strings.IndexByte("!?/", next) >= 0 {
			return at
		}
	}
}

// tagOrComment: the tag that the "<" at p begins (markupIn), and where it
// ends; -1: nowhere. Without a name it is a comment.
func tagOrComment(raw []byte, p int) (tag htmlTag, end int) {
	rest := raw[p+1:]
	name := bytes.TrimPrefix(rest, []byte("/"))
	switch {
	case bytes.HasPrefix(rest, []byte("!--")):
		return tag, commentPast(raw, p)
	case len(name) > 0 && asciiLetter(name[0]):
		return readTag(raw, p)
	}
	return tag, closeAfter(raw, p)
}

// markup: past what the "<" at p begins; -1 where that has no end, as a
// browser takes all that follows into it.
func (w *strangerWalk) markup(raw []byte, p int) int {
	tag, end := tagOrComment(raw, p)
	if tag.name == "" || end < 0 {
		return end
	}
	w.code = noCode
	w.cut = w.cut && strangerInline[tag.name]
	if !strangerInline[tag.name] && !strangerLineTags[tag.name] {
		w.target, w.gone, w.link = openTarget{}, false, false
	}
	if w.gone {
		w.gone = tag.name != "a"
		return end
	}
	switch {
	case tag.closing:
		w.endTag(tag)
	case tag.name == "a" && w.saysTarget(tag, raw, end):
		w.write(AnotherPage, true)
		_, past := linkWords(raw, end)
		return past
	case tag.name == "style":
		return w.style(raw, end, tag.selfClosing)
	default:
		w.startTag(tag)
	}
	return end
}

// saysTarget: the link that tag, which ends at p, starts opens nothing, and
// its words are only the name of what it was to open.
func (w *strangerWalk) saysTarget(tag htmlTag, raw []byte, p int) bool {
	words, _ := linkWords(raw, p)
	for _, name := range []string{"href", "xlink:href"} {
		if target := tag.attr(name); target != "" && w.namesUnopened(words, target) {
			return true
		}
	}
	return false
}

// namesUnopened: words are only the name of what is at target, a link's
// that opens nothing for strangers.
func (w *strangerWalk) namesUnopened(words, target string) bool {
	if given, ok := strings.CutPrefix(target, unopened); ok {
		plain, err := url.PathUnescape(strings.TrimSuffix(given, "/"))
		return err != nil || mdtext.SaysTarget(words, plain)
	}
	if !mdtext.SaysTarget(words, target) {
		return false
	}
	_, opens := w.opens(target)
	return !opens
}

// opens: Link, but for a "#part" the page is known not to have; any other is
// noted, to be looked for.
func (w *strangerWalk) opens(target string) (string, bool) {
	addr, ok := w.Link(target)
	if part, own := strings.CutPrefix(addr, "#"); own && ok {
		if ok = !w.dead[part] && !w.noParts; ok {
			w.parts[part] = true
		}
	}
	return addr, ok
}

// linkWords: the text of the link whose start tag ends at p, and where that
// ends: past its "</a>", or before the next link or the end of what it is in.
func linkWords(raw []byte, p int) (words string, past int) {
	var text []byte
	depth := 0 // of the blocks in it
	for p < len(raw) {
		n := markupIn(raw[p:])
		if n < 0 {
			text, p = append(text, raw[p:]...), len(raw)
			break
		}
		text = append(text, raw[p:p+n]...)
		p += n
		tag, next := tagOrComment(raw, p)
		if next < 0 {
			p = len(raw)
			break
		}
		if tag.name == "a" {
			if tag.closing {
				p = next
			}
			break
		}
		if depth += blockStep(tag); depth < 0 {
			break
		}
		p = next
	}
	return gohtml.UnescapeString(string(text)), p
}

// blockStep: how much deeper in blocks what follows tag is.
func blockStep(tag htmlTag) int {
	switch {
	case tag.name == "" || strangerInline[tag.name] || strangerLineTags[tag.name] || strangerVoid[tag.name]:
		return 0
	case tag.closing:
		return -1
	case tag.selfClosing:
		return 0
	}
	return 1
}

// text: a text between tags, its references read and written anew.
func (w *strangerWalk) text(raw string) {
	if raw == "" || w.gone || w.code != noCode && w.target.open() {
		return
	}
	text := gohtml.UnescapeString(raw)
	if w.link {
		_, after, ends := strings.Cut(text, "]]")
		if w.link, text = !ends, strings.TrimLeft(after, "]"); text == "" {
			return
		}
	}
	switch w.code {
	case noCode:
		text = w.words(text)
	case mathCode:
		text = w.Drawn(texCommentRE.ReplaceAllString(text, "$1"))
	case diagramCode:
		text = w.Drawn(diagramUnseenRE.ReplaceAllString(text, ""))
	}
	if w.head != nil && !w.head.unnamed {
		w.head.words = append(w.head.words, text...)
	}
	w.write(gohtml.EscapeString(text), true)
}

// words: text, words of the page, without what they may not say: the rest
// of an address or a target the text before it started, a target or a
// wikilink that tags cut, and what Words takes out.
func (w *strangerWalk) words(text string) string {
	link := ""
	if i := strings.LastIndex(text, "[["); i >= 0 && !strings.Contains(text[i:], "]]") && linkEnds(w.ahead) {
		text, link, w.link = text[:i], mdtext.AnotherPage, true
	}
	if w.cut {
		if text = afterName(text); text+link == "" {
			return "" // it may go on past the next tag too
		}
	}
	text = w.untargeted(&w.target, text, w.ahead) + link
	seen := w.Words(text)
	w.cut = seen != text && strings.HasSuffix(seen, mdtext.AnotherPage)
	return seen
}

// linkEnds: a "[[" before ahead, which starts with a tag, has its "]]" in it,
// in the same paragraph; not looked for further than a name goes.
func linkEnds(ahead []byte) bool {
	const far = 4096
	before, _, found := bytes.Cut(ahead[:min(len(ahead), far)], []byte("]]"))
	for found {
		n := bytes.IndexByte(before, '<')
		if n < 0 {
			return true
		}
		before = bytes.TrimPrefix(before[n+1:], []byte("/"))
		name := asciiLower(before[:tagNameEnd(before, 0)])
		found = strangerInline[name] || strangerLineTags[name]
	}
	return false
}

// afterName: text without the rest of an address it starts with, where it
// goes on with a name's letters.
func afterName(text string) string {
	if text == "" || !asciiAlnum(text[0]) && text[0] < 0x80 && !strings.ContainsRune("/%-_=&#", rune(text[0])) {
		return text
	}
	return text[len(text)-len(strings.TrimLeftFunc(text, func(r rune) bool { return !strings.ContainsRune(" \t\r\n<>\"", r) })):]
}

// write: html to the output, and to the label of the heading it is in.
func (w *strangerWalk) write(html string, label bool) {
	w.out = append(w.out, html...)
	if label && w.head != nil {
		w.head.label = append(w.head.label, html...)
	}
}

// startTag writes tag as the lists allow it.
func (w *strangerWalk) startTag(tag htmlTag) {
	switch {
	case !strangerTags[tag.name]:
		return
	case tag.name == "input":
		w.checkbox(tag)
		return
	case tag.name == "iframe":
		w.frame(tag)
		return
	}
	classes := strings.Fields(tag.attr("class"))
	w.code = codeOf(tag.name, classes)
	clean := w.attrs(tag)
	if tag.name == "img" && !clean.has("src") {
		w.write(anImage, true)
		return
	}
	if tag.name == "a" && slices.Contains(classes, "wikilink") && !clean.has("href") {
		w.write(AnotherPage, true)
		w.gone = true
		return
	}
	if id := clean.attr("id"); id != "" && headingLevel(tag.name) == 0 {
		w.ids[id] = true
	}
	if w.head != nil && tag.name == "a" {
		w.head.unnamed = slices.Contains(classes, "footnote-ref") || slices.Contains(classes, "external-image")
	}
	level := headingLevel(tag.name)
	start := len(w.out)
	w.write(clean.String(), strangerLabelTags[tag.name])
	if level > 0 {
		w.head = &strangerHeading{tag: clean, start: start, end: len(w.out), level: level}
	}
}

// codeOf: what the text after a start tag called name of these classes is.
func codeOf(name string, classes []string) codeKind {
	switch {
	case name == "code" && slices.Contains(classes, "language-mermaid"):
		return diagramCode
	case name == "code" || name == "pre":
		return shownCode
	case (name == "span" || name == "div") && slices.Contains(classes, "math"):
		return mathCode
	}
	return noCode
}

// checkbox writes the render's own box, which a stranger can't tick; a
// page's own input is text by now (defusedTagRE).
func (w *strangerWalk) checkbox(tag htmlTag) {
	box := htmlTag{name: "input", attrs: []htmlAttr{{"class", "task-list-item-checkbox"}, {"type", "checkbox"}, {"disabled", ""}}}
	if tag.has("checked") {
		box.attrs = append(box.attrs, htmlAttr{"checked", ""})
	}
	w.write(box.String(), false)
}

// headingLevel: 1 to 6 for h1 to h6, else 0.
func headingLevel(name string) int {
	if len(name) == 2 && name[0] == 'h' && name[1] >= '1' && name[1] <= '6' {
		return int(name[1] - '0')
	}
	return 0
}

// endTag writes tag's end, and with a heading's what the heading as a
// whole decides: its id, and its line in the contents.
func (w *strangerWalk) endTag(tag htmlTag) {
	if !strangerTags[tag.name] || strangerVoid[tag.name] || tag.name == "iframe" {
		return
	}
	level := headingLevel(tag.name)
	if h := w.head; h != nil && level > 0 {
		w.head = nil
		if id := h.tag.attr("id"); !h.saysID(id) {
			body := string(w.out[h.end:])
			w.out = append(append(w.out[:h.start], h.tag.without("id").String()...), body...)
		} else if id != "" {
			w.ids[id] = true
			if h.level == 2 || h.level == 3 {
				w.toc = append(w.toc, TOCEntry{h.level, id, strings.TrimSpace(string(h.label))})
			}
		}
	}
	if w.head != nil && tag.name == "a" {
		w.head.unnamed = false
	}
	w.write("</"+tag.name+">", strangerLabelTags[tag.name])
}

// saysID: id says no more than the heading does: it is what its words make
// (mdtext.HeadingID), maybe with a number (headingIDs); one made of what
// they no longer say isn't. One with "user-content-" in front is a word of
// Zonewiki's own list (HeadingID) or the page's writer's.
func (h *strangerHeading) saysID(id string) bool {
	letters := func(id string) string { return strings.ReplaceAll(id, "-", "") }
	number, ok := strings.CutPrefix(letters(id), letters(mdtext.HeadingID(string(h.words))))
	return ok && strings.Trim(number, "0123456789") == "" || strings.HasPrefix(id, "user-content-")
}

// frame writes a frame of a file that may be loaded, sealed as htmlFrame
// seals it, and empty: what stands in it is no part of it.
func (w *strangerWalk) frame(tag htmlTag) {
	addr, ok := w.Load(tag.attr("src"))
	if !ok {
		return
	}
	out := htmlTag{name: "iframe", attrs: []htmlAttr{{"src", addr}, {"title", w.Words(tag.attr("title"))}, {"sandbox", ""}, {"referrerpolicy", "no-referrer"}}}
	w.write(out.String()+"</iframe>", false)
}

// style writes the <style> whose text starts at p, if all of it may be,
// and gives where it ends; -1 where it doesn't. A browser reads its text as
// it stands, but in an <svg> as markup, references decoded: only one that
// is the same either way, without "&" and "<", may be. One that ends itself
// ("<style/>") does so in an <svg> alone: what follows is read as markup.
func (w *strangerWalk) style(raw []byte, p int, selfClosing bool) int {
	if selfClosing {
		return p
	}
	end := rawTextEnd(raw, p, "style")
	if end >= len(raw) {
		return -1
	}
	if css, ok := w.css(string(raw[p:end])); ok && !strings.ContainsAny(css, "<&") {
		w.write("<style>"+css+"</style>", false)
	}
	_, past := readTag(raw, end)
	return past
}

// attrs: tag with the attributes a stranger's page may have, each once (a
// browser takes the first), its addresses asked for. A link that opens
// nothing has no title and no other words: they may be the other page's.
func (w *strangerWalk) attrs(tag htmlTag) htmlTag {
	out := htmlTag{name: tag.name, selfClosing: tag.selfClosing}
	seen := map[string]bool{}
	for _, a := range tag.attrs {
		if seen[a.name] {
			continue
		}
		seen[a.name] = true
		if value, ok := w.value(tag.name, a); ok {
			out.attrs = append(out.attrs, htmlAttr{a.name, value})
		}
	}
	switch {
	case seen["href"] && !out.has("href"):
		return out.without("title").without("aria-label").without("alt")
	case out.name == "a" && isOutside(out.attr("href")):
		out.attrs = append(out.attrs, htmlAttr{"target", "_blank"}, htmlAttr{"rel", "noopener noreferrer"})
	case out.name == "img" && out.has("src"):
		// Only those in sight are asked for: a link's files take turns, and one
		// past a full line is refused (slots.NewQueued).
		out.attrs = append(out.attrs, htmlAttr{"loading", "lazy"})
	}
	return out
}

// value: what the attribute a of a tag called name is written as; ok false:
// not at all.
func (w *strangerWalk) value(name string, a htmlAttr) (string, bool) {
	switch {
	case strangerAddress[a.name]:
		return w.address(name, a)
	case strangerPaint[a.name]:
		return w.css(a.value)
	case strangerAttrs[a.name] || strings.HasPrefix(a.name, "aria-"):
		if a.name == "id" || a.name == "name" { // no other id would be found, and defuse put a word before it
			own := strings.TrimPrefix(a.value, "user-content-")
			return a.value, w.Words(own) == own
		}
		var target openTarget
		return w.Words(w.untargeted(&target, a.value, nil)), true
	}
	return "", false
}

// isOutside: addr is on another site.
func isOutside(addr string) bool {
	_, ok := urlHost(addr)
	return ok
}

// address: what a, an attribute of a tag called name that holds an address,
// is written as; ok false: not at all.
func (w *strangerWalk) address(name string, a htmlAttr) (string, bool) {
	value := strings.TrimFunc(a.value, func(r rune) bool { return r <= ' ' })
	switch {
	case strings.HasPrefix(value, unopened):
		return "", false
	case a.name == "href" && (name == "a" || name == "area"):
		return w.opens(value)
	case a.name == "srcset":
		return w.srcset(a.value)
	case a.name == "src" || a.name == "poster" || name == "image":
		return w.Load(value)
	}
	// An SVG's reference to a part of itself.
	return value, strings.HasPrefix(value, "#") && w.Words(value) == value
}

// srcset: a srcset with each picture's address asked for; ok false where
// one may not be loaded.
func (w *strangerWalk) srcset(value string) (string, bool) {
	var b strings.Builder
	at := 0
	for _, u := range SrcsetURLs(value) {
		addr, ok := w.Load(value[u[0]:u[1]])
		if !ok {
			return "", false
		}
		b.WriteString(value[at:u[0]] + addr)
		at = u[1]
	}
	rest := value[at:]
	return b.String() + rest, at > 0 && w.Words(rest) == rest
}
