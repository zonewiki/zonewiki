// A tag and a comment as a browser's tokenizer reads them, and a tag
// written anew, for the render strangers get (strangers.go).

package render

import (
	"bytes"
	gohtml "html"
	"slices"
	"strings"
)

// htmlAttr: an attribute, its name lowercased, its value decoded.
type htmlAttr struct{ name, value string }

// htmlTag: a tag, its name lowercased, its attributes in order.
type htmlTag struct {
	name                 string
	attrs                []htmlAttr
	closing, selfClosing bool
}

// attr: the value of the first attribute called name; "" without one.
func (t htmlTag) attr(name string) string {
	if i := t.index(name); i >= 0 {
		return t.attrs[i].value
	}
	return ""
}

func (t htmlTag) has(name string) bool { return t.index(name) >= 0 }

func (t htmlTag) index(name string) int {
	return slices.IndexFunc(t.attrs, func(a htmlAttr) bool { return a.name == name })
}

// without: t without its attributes called name.
func (t htmlTag) without(name string) htmlTag {
	t.attrs = slices.DeleteFunc(slices.Clone(t.attrs), func(a htmlAttr) bool { return a.name == name })
	return t
}

// String: the start tag, each value quoted and escaped, so that it has one
// reading.
func (t htmlTag) String() string {
	var b strings.Builder
	b.WriteString("<" + t.name)
	for _, a := range t.attrs {
		b.WriteString(" " + a.name + `="` + gohtml.EscapeString(a.value) + `"`)
	}
	if t.selfClosing {
		b.WriteString(" /")
	}
	return b.String() + ">"
}

// readTag: the tag that starts at the "<" at p ("<a", "</a") and where it
// ends, as a browser's tokenizer reads it; end -1 where it never does.
func readTag(raw []byte, p int) (tag htmlTag, end int) {
	p++
	if raw[p] == '/' {
		tag.closing = true
		p++
	}
	n := tagNameEnd(raw, p)
	tag.name = asciiLower(raw[p:n])
	for p = n; p < len(raw); {
		switch {
		case raw[p] == '>':
			return tag, p + 1
		case raw[p] == '/' || attrSpace(raw[p]):
			tag.selfClosing = raw[p] == '/'
			p++
		default:
			tag.selfClosing = false
			var a htmlAttr
			if a, p = readAttr(raw, p); p < 0 {
				return tag, -1
			}
			tag.attrs = append(tag.attrs, a)
		}
	}
	return tag, -1
}

// readAttr: the attribute at p and where it ends; -1: it runs to raw's end.
func readAttr(raw []byte, p int) (htmlAttr, int) {
	end := attrNameEnd(raw, p+1) // a first "=" is the name's
	a := htmlAttr{name: asciiLower(raw[p:end])}
	eq := skipAttrSpace(raw, end)
	if eq >= len(raw) || raw[eq] != '=' {
		return a, end
	}
	from, to, next := attrValue(raw, skipAttrSpace(raw, eq+1))
	if next >= 0 {
		a.value, _ = decodeAttr(raw[from:to])
	}
	return a, next
}

// commentPast: where the comment whose "<!--" is at p ends; -1: it runs to
// raw's end. Only what may be its own is read, not all that follows.
func commentPast(raw []byte, p int) int {
	if i := bytes.Index(raw[p+4:], []byte("-->")); i >= 0 {
		raw = raw[:p+4+i+3]
	}
	return commentEnd(raw, p+4)
}
