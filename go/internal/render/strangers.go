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
	"slices"
	"strings"

	"zonewiki/internal/mdtext"
)

// AnotherPage: what Env.Wikilink gives for a link its reader may not
// follow, words and all. A heading that holds it keeps no id, which was
// made from the link as written.
const AnotherPage = `<span class="another-page">` + mdtext.AnotherPage + `</span>`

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
// headings, whose labels are cleaned with it (Env.TOC's are not).
func (s Strangers) Clean(rendered string) (string, []TOCEntry) {
	w := &strangerWalk{Strangers: s}
	raw := []byte(rendered)
	for at := 0; at >= 0 && at < len(raw); {
		n := bytes.IndexByte(raw[at:], '<')
		if n < 0 {
			w.text(string(raw[at:]))
			break
		}
		w.text(string(raw[at : at+n]))
		at = w.markup(raw, at+n)
	}
	return string(w.out), w.toc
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
	changed bool // it named what it may not: its id does too
}

// markup: past what the "<" at p begins; -1 where that has no end, as a
// browser takes all that follows into it.
func (w *strangerWalk) markup(raw []byte, p int) int {
	rest := raw[p+1:]
	name := bytes.TrimPrefix(rest, []byte("/"))
	switch {
	case bytes.HasPrefix(rest, []byte("!--")):
		return commentPast(raw, p)
	case len(name) > 0 && asciiLetter(name[0]):
	case len(rest) > 0 && strings.IndexByte("!?/", rest[0]) >= 0: // a comment to a browser
		return closeAfter(raw, p)
	default:
		w.text("<")
		return p + 1
	}
	tag, end := readTag(raw, p)
	if end < 0 {
		return -1
	}
	w.code = noCode
	w.cut = w.cut && strangerInline[tag.name]
	switch {
	case tag.closing:
		w.endTag(tag)
	case tag.name == "style":
		return w.style(raw, end)
	default:
		w.startTag(tag)
	}
	return end
}

// text: a text between tags, its references read and written anew.
func (w *strangerWalk) text(raw string) {
	if raw == "" {
		return
	}
	text := gohtml.UnescapeString(raw)
	switch w.code {
	case noCode:
		if w.cut {
			if text = afterName(text); text == "" {
				return // it may go on past the next tag too
			}
		}
		seen := w.Words(text)
		w.cut = seen != text && strings.HasSuffix(seen, mdtext.AnotherPage)
		if seen != text {
			w.changed()
		}
		text = seen
	case mathCode:
		text = w.Drawn(texCommentRE.ReplaceAllString(text, "$1"))
	case diagramCode:
		text = w.Drawn(diagramUnseenRE.ReplaceAllString(text, ""))
	}
	w.write(gohtml.EscapeString(text), true)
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
		w.changed()
		return
	}
	if tag.name == "span" && slices.Contains(classes, "another-page") {
		w.changed()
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

// changed: the heading it is in names what it may not.
func (w *strangerWalk) changed() {
	if w.head != nil {
		w.head.changed = true
	}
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
		id := h.tag.attr("id")
		if h.changed {
			body := string(w.out[h.end:])
			w.out = append(append(w.out[:h.start], h.tag.without("id").String()...), body...)
		} else if h.level > 1 && h.level < 4 && id != "" {
			w.toc = append(w.toc, TOCEntry{h.level, id, strings.TrimSpace(string(h.label))})
		}
	}
	w.write("</"+tag.name+">", strangerLabelTags[tag.name])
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
// and gives where it ends; -1 where it doesn't.
func (w *strangerWalk) style(raw []byte, p int) int {
	end := rawTextEnd(raw, p, "style")
	if end >= len(raw) {
		return -1
	}
	if css, ok := w.css(string(raw[p:end])); ok && !strings.Contains(css, "<") {
		w.write("<style>"+css+"</style>", false)
	}
	_, past := readTag(raw, end)
	return past
}

// attrs: tag with the attributes a stranger's page may have, each once (a
// browser takes the first), its addresses asked for. A link that opens
// nothing has no title: it may be the other page's.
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
		return out.without("title")
	case out.name == "a" && isOutside(out.attr("href")):
		out.attrs = append(out.attrs, htmlAttr{"target", "_blank"}, htmlAttr{"rel", "noopener noreferrer"})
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
		return w.Words(a.value), true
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
	case a.name == "href" && (name == "a" || name == "area"):
		return w.Link(value)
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
	for _, u := range srcsetURLs(value) {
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
