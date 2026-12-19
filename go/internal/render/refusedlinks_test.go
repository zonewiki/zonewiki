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

// A refused href inside a tag defuse makes text (<textarea>, <script>,
// and with NoStyle <style>) is dropped: the browser reads what the tag
// held as markup, so the link would be live.
func TestRefusedLinksInsideDefusedTags(t *testing.T) {
	t.Parallel()
	refuses := func(href string) bool { return strings.HasPrefix(href, "../../") }
	for _, c := range []struct {
		src     string
		noStyle bool
	}{
		{`<textarea><a href="../../main/t1">z</a></textarea>`, false},
		{`<script><a href="../../main/t1">z</a></script>`, false},
		{`<style><a href="../../main/t1">z</a></style>`, true},
		{"<div>\n<textarea title=\"<a href=../../main/t1>\">z</textarea>\n</div>", false},
	} {
		html := render(t, c.src+"\n", Env{Refuses: refuses, NoStyle: c.noStyle})
		expectNot(t, html, "main/t1")
		expectIn(t, html, ">z")
	}
	// Without NoStyle the <style> stays; the href in its text goes all the
	// same (inside <svg> its text would be markup: the reader fails closed).
	html := render(t, "<style><a href=\"../../main/t1\">z</a></style>\n", Env{Refuses: refuses})
	expectIn(t, html, "<style><a")
	expectNot(t, html, "main/t1")
}

// What a block leaves open over many chunks after it (an element's text,
// a comment) is carried as a short stand-in, not its bytes (each chunk is
// read once more, not all before it): the carry stays short, and a link
// that only the browser reading on from the block sees live, after a
// comment's "</xmp>" thousands of chunks later, is still dropped.
func TestRefusedLinksLongOpenCarry(t *testing.T) {
	t.Parallel()
	refuses := func(href string) bool { return strings.HasPrefix(href, "../../") }
	src := "<xmp>\n\n" + strings.Repeat("<b>x</b> ", 20000) +
		"<!-- </xmp><a href=\"../../main/out\">o</a> -->\n"
	expectNot(t, render(t, src, Env{Refuses: refuses}), "main/out")
	for _, open := range []string{"<!--", "<xmp>", "<div title='"} {
		r := &zoneRenderer{env: &Env{Refuses: refuses}}
		r.dropRefused([]byte(open))
		for range 1000 {
			r.dropRefused([]byte("<b>x</b>"))
		}
		for k, c := range r.htmlCarry {
			if len(c) > carryShort {
				t.Errorf("%s: carry %d is %d bytes: %q", open, k, len(c), c)
			}
		}
	}
}

// carryOn's stand-in for what a long chunk left open is read on from as
// the whole is: the same hrefs dropped from the next chunk, which leaves
// the browser inside something or not alike, in every reading.
func TestRefusedLinksCarryOnStandIn(t *testing.T) {
	t.Parallel()
	refuses := func(href string) bool { return strings.HasPrefix(href, "../../") }
	long := strings.Repeat("x y ", 30)
	opens := []string{
		"<!--" + long, "<!--" + long + "-", "<!--" + long + "--", "<!--" + long + "--!",
		"<!x" + long, "<?" + long, "</ " + long, "</div title=\"" + long,
		"<div title=\"" + long, "<div title='" + long, "<div title=" + strings.Repeat("x", 80),
		"<div" + strings.Repeat(" a=b", 20) + " abc", "<div" + strings.Repeat(" a=b", 20) + " abc  ",
		"<div" + strings.Repeat(" a=b", 20) + " abc = ", "<div" + strings.Repeat(" a=b", 20) + " / ",
		"<title>" + long, "<title>" + long + "</tit", "<xmp>" + long + "<", "<noscript>" + long,
		"<plaintext>" + long, "<" + strings.Repeat("a", 80),
	}
	nexts := []string{
		`<a href="../../x">`, `le><a href="../../x">`, `"> <a href=../../x>`, `'> <a href=../../x>`,
		`-> <a href=../../x>`, `> <a href=../../x>`, ` href=../../x>`, `=../../x> <a href=../../y>`,
		`href=../../x>`, `<!-- x --> <a href=../../x>`, `</title> <a href=../../x>`,
		`/xmp><a href=../../x>`, `</noscript><a href=../../x>`, `<b title="x">`,
	}
	for _, rd := range []htmlReading{{scripting: true, defused: true}, {defused: true}, {defused: true, markup: true}} {
		for _, o := range opens {
			carry := carryOn([]byte(o), rd)
			if len(carry) > carryShort && carry[1] != 'a' { // a name going on stays
				t.Fatalf("%v: carryOn(%q) = %q", rd, o, carry)
			}
			for _, n := range nexts {
				whole := string(dropRefusedHrefsAs([]byte(o+n), len(o), nil, refuses, rd)[len(o):])
				short := string(dropRefusedHrefsAs([]byte(string(carry)+n), len(carry), nil, refuses, rd)[len(carry):])
				if whole != short || (carryOn([]byte(o+n), rd) == nil) != (carryOn([]byte(string(carry)+n), rd) == nil) {
					t.Errorf("%v: %q then %q: whole %q, stand-in %q gives %q", rd, o, n, whole, carry, short)
				}
			}
		}
	}
}

// Inside <svg> or <math> the elements whose text holds no tags in HTML
// (xmp, iframe, noembed, noframes, plaintext, style) are foreign: their
// text is markup, "<xmp/>" closes at once, and a <p> leaves the svg. A
// refused href there is dropped, on a page and in a note (NoStyle): the
// reader takes no element's text as raw in one reading.
func TestRefusedLinksInsideForeignContent(t *testing.T) {
	t.Parallel()
	refuses := func(href string) bool { return strings.HasPrefix(href, "../") }
	var srcs []string
	for _, el := range []string{"xmp", "iframe", "noembed", "noframes", "plaintext", "style", "title", "noscript"} {
		srcs = append(srcs,
			"<div>\n<svg><"+el+"><p><a href=\"../main/x\">z</a>\n</div>",
			"<div>\n<svg><"+el+"/></svg><a href=\"../main/x\">z</a>\n</div>",
			"<div>\n<math><"+el+"><p><a href=\"../main/x\">z</a>\n</div>")
	}
	srcs = append(srcs, "<div>\n<svg>\n<style>\n<p><a href=\"../main/x\">z</a>\n</div>")
	for _, src := range srcs {
		for _, noStyle := range []bool{false, true} {
			if html := render(t, src+"\n", Env{Refuses: refuses, NoStyle: noStyle}); strings.Contains(html, "main/x") {
				t.Errorf("NoStyle %v: %q rendered a refused href:\n%s", noStyle, src, html)
			}
		}
	}
}
