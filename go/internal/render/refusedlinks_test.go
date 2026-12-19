package render

import (
	"slices"
	"strings"
	"testing"
)

// A link whose href Env.Refuses refuses is its text alone, as an unsafe
// link's, and not among the Links; one Uploads resolved is not asked, an
// image is not a link, and the rest stay as written.
func TestRefusedLinksAreTheirText(t *testing.T) {
	t.Parallel()
	var asked, links []string
	refuses := func(href string) bool {
		asked = append(asked, href)
		return strings.HasPrefix(href, "../../")
	}
	uploads := func(href string) (string, bool) {
		if href == "../../_assets/a.pdf" {
			return "/uploads/dev/a.pdf", true
		}
		return "", false
	}
	src := "[out](../../main/x.md) [*in*](../x.md) [deck](../../_assets/a.pdf) ![i](../../i.png) <https://x.org/../../y>\n"
	html := render(t, src, Env{Refuses: refuses, Uploads: uploads, Links: &links})
	expectIn(t, html, `<p>out <a href="../x.md"><em>in</em></a> <a href="/uploads/dev/a.pdf">deck</a> <img src="../../i.png" alt="i" />`)
	if strings.Contains(html, "main/x") {
		t.Errorf("a refused link's href rendered:\n%s", html)
	}
	if want := []string{"../x.md", "/uploads/dev/a.pdf", "../../i.png", "https://x.org/../../y"}; !slices.Equal(links, want) {
		t.Errorf("Links = %q; want %q", links, want)
	}
	if want := []string{"../../main/x.md", "../x.md"}; !slices.Equal(asked, want) {
		t.Errorf("asked %q; want the links Uploads left, %q", asked, want)
	}
	// Without Refuses every link stays.
	expectIn(t, render(t, "[out](../../main/x.md)\n", Env{}), `<a href="../../main/x.md">out</a>`)
}

// A raw HTML href Env.Refuses refuses, read as the browser reads it
// (entities decoded, the ends trimmed), is dropped, its tag left without
// a target; one Uploads resolves is not asked, a src is not a link, and
// the rest stay. Without Uploads it is dropped all the same.
func TestRefusedLinksRawHTMLHrefDropped(t *testing.T) {
	t.Parallel()
	var asked []string
	refuses := func(href string) bool {
		asked = append(asked, href)
		return strings.HasPrefix(href, "../../")
	}
	uploads := func(href string) (string, bool) {
		if href == "../../_assets/a.pdf" {
			return "/uploads/dev/a.pdf", true
		}
		return "", false
	}
	src := "<p><a href=\" &#46;./../main/x\">out</a> <a title=t href='../x.md'>in</a> <a href=../../_assets/a.pdf>deck</a> <img src=\"../../i.png\"> <a HREF=\"../../y\">up</a></p>\n"
	for _, env := range []Env{{Refuses: refuses, Uploads: uploads}, {Refuses: refuses}} {
		asked = nil
		html := render(t, src, env)
		for _, gone := range []string{"main/x", "../../y"} {
			if strings.Contains(html, gone) {
				t.Errorf("uploads %v: a refused href rendered (%s):\n%s", env.Uploads != nil, gone, html)
			}
		}
		for _, kept := range []string{`>out</a>`, `href='../x.md'`, `src="../../i.png"`, `>up</a>`} {
			expectIn(t, html, kept)
		}
		if env.Uploads != nil {
			expectIn(t, html, `/uploads/dev/a.pdf`)
		}
		if slices.Contains(asked, "../../_assets/a.pdf") == (env.Uploads != nil) || slices.Contains(asked, "../../i.png") {
			t.Errorf("uploads %v: asked %q", env.Uploads != nil, asked)
		}
	}
	expectIn(t, render(t, src, Env{}), `HREF="../../y"`)
}

// A climbing xlink:href (an SVG <a>'s link where it has no href) is
// dropped as an href is, but no upload is resolved in it (as before); in
// an HTML block, a link inside <noscript>, live for a reader with
// scripting off, is dropped too (no upload resolved there, as before),
// and so is one a reader with scripting on sees after a </noscript> that
// a reader without it reads inside an attribute.
func TestRefusedLinksRawHTMLXlinkAndNoscript(t *testing.T) {
	t.Parallel()
	refuses := func(href string) bool { return strings.HasPrefix(href, "../../") }
	uploads := func(href string) (string, bool) { return "/uploads/dev/a.png", href == "../a.png" }
	src := "<svg><a xlink:href=\"../../main/x\"><text>x</text></a><a xlink:href=\"../a.png\">in</a></svg>\n\n" +
		"<noscript>\n<a href=\"../../main/y\">y</a> <img src=\"../a.png\">\n</noscript>\n\n" +
		"<noscript>\n<a title=\"</noscript><a href=../../main/z>\">z</a>\n</noscript>\n"
	html := render(t, src, Env{Refuses: refuses, Uploads: uploads})
	for _, gone := range []string{"main/x", "main/y", "main/z"} {
		if strings.Contains(html, gone) {
			t.Errorf("a refused link rendered (%s):\n%s", gone, html)
		}
	}
	for _, kept := range []string{`xlink:href="../a.png"`, `<text>x</text>`, `>y</a>`, `src="../a.png"`} {
		expectIn(t, html, kept)
	}
}

// Raw HTML split over chunks is read as one, as the browser reads it on:
// a <noscript>, <title> or <xmp> opened in one inline part or block
// and closed inside a comment in the next makes that comment's link
// live, so it is dropped; so is a link in a tag a block leaves open,
// which the markup after it closes, and its last attribute where it is
// unfinished (it may become an href). A link the browser reads as text
// stays, and a closed chunk's state is not carried on.
func TestRefusedLinksRawHTMLSplitOverParts(t *testing.T) {
	t.Parallel()
	refuses := func(href string) bool { return strings.HasPrefix(href, "../../") }
	src := "a <noscript> b <!-- </noscript><a href=\"../../main/a\">a</a> --> c\n\n" +
		"d <title> e <!-- </title><a href=\"../../main/b\">b</a> -->\n\n" +
		"<xmp>\n\nf <!-- </xmp><a href=\"../../main/c\">c</a> -->\n\n" +
		"<div>\n<a href=\"../../main/d\"\n\ng\n\n" +
		"<div>\n<a title=t href=\"../../main/g\n\n<div>\n<a id=k href\n\n" +
		"<b>h</b> <!-- <a href=\"../../main/e\"> --> <a href=\"../x\">i</a>\n"
	html := render(t, src, Env{Refuses: refuses})
	for _, gone := range []string{"main/a", "main/b", "main/c", "main/d", "main/g", "k href"} {
		if strings.Contains(html, gone) {
			t.Errorf("a refused link rendered (%s):\n%s", gone, html)
		}
	}
	for _, kept := range []string{`<!-- <a href="../../main/e"> -->`, `<a href="../x">i</a>`, `<a title=t `} {
		expectIn(t, html, kept)
	}
}
