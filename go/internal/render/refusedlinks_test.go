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
	// The links Uploads left are asked, then the rendered hrefs.
	if want := []string{"../../main/x.md", "../x.md", "../x.md", "/uploads/dev/a.pdf", "https://x.org/../../y"}; !slices.Equal(asked, want) {
		t.Errorf("asked %q; want %q", asked, want)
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
// which the markup after it closes, and an href where it is unfinished.
// A refused link the browser reads as text (in a comment) goes too: hrefs
// are looked for in no context, failing closed; a permitted one stays.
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
	for _, gone := range []string{"main/a", "main/b", "main/c", "main/d", "main/g", "k href", "main/e"} {
		if strings.Contains(html, gone) {
			t.Errorf("a refused link rendered (%s):\n%s", gone, html)
		}
	}
	for _, kept := range []string{`<a href="../x">i</a>`, `<a title=t `} {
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

// A link only a browser reading on from a block sees live, after a
// comment's "</xmp>" thousands of chunks later, is dropped: every chunk is
// read for hrefs wherever they stand.
func TestRefusedLinksLongOpenCarry(t *testing.T) {
	t.Parallel()
	refuses := func(href string) bool { return strings.HasPrefix(href, "../../") }
	src := "<xmp>\n\n" + strings.Repeat("<b>x</b> ", 20000) +
		"<!-- </xmp><a href=\"../../main/out\">o</a> -->\n"
	expectNot(t, render(t, src, Env{Refuses: refuses}), "main/out")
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

// Round 3's probes: a browser mixes contexts (HTML raw text, then foreign
// content in <svg> or <math>, a <template>, a <noscript>), which no
// reading of the whole chunk follows. Every href the browser may read is
// checked wherever it stands, so the refused one goes, on a page and in a
// note (NoStyle), in an HTML block and split over inline chunks.
func TestRefusedLinksAnyContext(t *testing.T) {
	t.Parallel()
	refuses := func(href string) bool { return strings.HasPrefix(href, "../") }
	probes := []string{
		`<xmp><!--</xmp><svg><xmp><a href="../main/x"><text y="20">z</text></a></svg>`,
		`<style><!--</style><svg><style><a href="../main/x">z</a></svg>`,
		`<iframe><!--</iframe><math><mtext><svg><xmp><a href="../main/x">z</a></svg></math>`,
		`<title><!--</title><svg><xmp><p><a href="../main/x">z</a>`,
		`<template><xmp><!--</xmp><svg><xmp><a href="../main/x">z</a></template>`,
		`<XMP><!--</XMP><SVG><XMP><A HREF="../main/x">z</A></SVG>`,
		`<noscript><xmp><!--</xmp><svg><xmp><a href="../main/x">z</a></noscript>`,
		`<svg><![CDATA[ x ]]><xmp><a href="../main/x">z</a></svg>`,
		`<svg></svg><xmp><!--</xmp><svg><xmp><a href="../main/x">z</a></svg>`,
		`<xmp><!--<b title="</xmp><svg><xmp><a href=../main/x>z</a></svg>`,
		`<svg><a xlink:href="../main/x">z</a><a xLink:HREF = '../main/x'>z</a></svg>`,
	}
	for _, p := range probes {
		for _, src := range []string{"<div>\n" + p + "\n</div>\n", "y " + p + "\n"} {
			for _, env := range []Env{{Refuses: refuses}, {Refuses: refuses, NoStyle: true, LineBreaks: true}} {
				if html := render(t, src, env); strings.Contains(html, "main/x") {
					t.Errorf("NoStyle %v: %q rendered a refused href:\n%s", env.NoStyle, src, html)
				}
			}
		}
	}
}

// A value, a name or its "=" a block leaves open goes on in what the
// render writes after it, as the browser reads on: the whole render is
// read, so a refused value split so goes, a permitted one stays, and an
// href the next block spells is read there.
func TestRefusedLinksValueSplitOverChunks(t *testing.T) {
	t.Parallel()
	refuses := func(href string) bool { return strings.HasPrefix(href, "../") }
	for _, c := range []struct {
		open, next string
		kept       bool
	}{
		{`<a href="../ma`, `in/x">z</a>`, false},
		{`<a href="x`, `">z</a>`, true},
		{`<a href='`, `'>z</a>`, true},
		{`<a href=`, `>z</a>`, true},
		{`<a href =  `, `"../main/x">z</a>`, true}, // the value is "<div>…": not refused
		{`<a HREF`, `="x">z</a>`, true},
		{`<a title="x href='`, `' href="../main/x">z</a>`, true}, // its first href is permitted
		{`<!-- <a href="`, `--> <a href=../main/x>z</a>`, false},
	} {
		src := "<div>\n" + c.open + "\n\n<div>" + c.next + "\n"
		for _, noStyle := range []bool{false, true} {
			h := render(t, src, Env{Refuses: refuses, NoStyle: noStyle})
			if string(dropRefusedHrefs([]byte(h), refuses)) != h || strings.Contains(strings.ToLower(h), "href") != c.kept {
				t.Errorf("%q then %q: rendered\n%s", c.open, c.next, h)
			}
		}
	}
	// Read on with nothing between (a render ends in what the page puts
	// after it), what is left of two renders holds no href to drop: what
	// may go on past the end is cut, a name too.
	for _, c := range [][2]string{
		{`<a href="../ma`, `in/x">`}, {`<a href=`, `../main/x>`}, {`<a href `, `=../main/x>`},
		{`<a hre`, `f="../main/x">`}, {`<a xlink:h`, `ref="../main/x">`}, {`<a h`, `ref=../main/x>`},
		{`<a hhh`, `ref=../main/x>`}, {`<a hrehre`, `f=../main/x>`}, {`<a href="../main/x`, `">`},
		{`<a title="href=`, `../main/x">`}, {`<a href="x href='`, `" ../main/x'>`},
	} {
		a, b := dropRefusedHrefs([]byte(c[0]), refuses), dropRefusedHrefs([]byte(c[1]), refuses)
		if both := string(a) + string(b); string(dropRefusedHrefs([]byte(both), refuses)) != both {
			t.Errorf("%q then %q: %q holds a refused href", c[0], c[1], both)
		}
	}
}

// What a dropped href leaves joins what was before it to what follows:
// an href whose value ran into the dropped one, or a name or its "="
// just before it, goes with it, so the join reads as no href.
func TestRefusedLinksDropJoinsNoHref(t *testing.T) {
	t.Parallel()
	refuses := func(href string) bool { return strings.HasPrefix(href, "../") }
	for _, src := range []string{
		`<a href="href='../a"b'../main/z">z</a>`,
		`<a href=href="../a b"../main/z>z</a>`,
		`<a href= href='../a'../main/z>z</a>`,
		`<a href href='../a'=../main/z>z</a>`,
		`<a hre href='../a'f=../main/z>z</a>`,
		`<a title="h" href='../a'ref=../main/z>z</a>`,
		`<a href="x href='../a"b' href="../main/z">z</a>`,
	} {
		for _, wrap := range []string{"<div>\n" + src + "\n</div>\n", "y " + src + "\n"} {
			if h := render(t, wrap, Env{Refuses: refuses}); string(dropRefusedHrefs([]byte(h), refuses)) != h {
				t.Errorf("%q rendered a refused href:\n%s", wrap, h)
			}
		}
		out := dropRefusedHrefs([]byte(src), refuses)
		if again := dropRefusedHrefs(out, refuses); string(again) != string(out) {
			t.Errorf("%q: %q holds a refused href", src, out)
		}
	}
}

// Markdown text a tag raw HTML left open takes in: a code span keeps its
// quote, which ends a value the block left open, and the href after it
// in the text is live; the whole render is read, so it goes.
func TestRefusedLinksInMarkdownText(t *testing.T) {
	t.Parallel()
	refuses := func(href string) bool { return strings.HasPrefix(href, "../") }
	for _, src := range []string{
		"<div>\n<a title='\n\n`' href=../main/x z`\n",
		"<div>\n<a title=\"\n\n`\" href=../main/x z`\n",
		"<div>\n<a title='\n\n- y\n- `' href=../main/x z`\n",
		"<div>\n<a title='\n\n> `' href=../main/x z`\n",
	} {
		for _, noStyle := range []bool{false, true} {
			h := render(t, src, Env{Refuses: refuses, NoStyle: noStyle, LineBreaks: noStyle})
			if string(dropRefusedHrefs([]byte(h), refuses)) != h || strings.Contains(h, "href") {
				t.Errorf("NoStyle %v: %q rendered a refused href:\n%s", noStyle, src, h)
			}
		}
	}
}

// SVG SMIL elements can set an href the scan never reads as one
// (attributeName="href" to="…"): they are defused, their animation lost.
func TestRefusedLinksSMILDefused(t *testing.T) {
	t.Parallel()
	refuses := func(href string) bool { return strings.HasPrefix(href, "../../") }
	for _, el := range []string{"set", "animate", "animateMotion", "animateTransform", "SET"} {
		src := "<div>\n<svg><a><" + el + ` attributeName="href" to="../../main/x" values="../../main/x"/><text>t</text></a></svg>` + "\n</div>\n"
		html := render(t, src, Env{Refuses: refuses})
		expectIn(t, html, "&lt;"+el+" ")
		expectNot(t, html, "<"+el+" ")
	}
}

// A quote the renderer writes in text, a code span or a code block is
// &#39;, as goldmark writes a '"' as &quot;: an href='…' in the output
// comes only from raw HTML, so a code span showing one opens no value
// that runs to the end of the render and takes the rest with it.
func TestRefusedLinksTextQuoteOpensNoValue(t *testing.T) {
	t.Parallel()
	refuses := func(href string) bool { return strings.HasPrefix(href, "../../") }
	src := "Use `<a href='` here.\n\n```\n<a href='\n```\n\n    <a href='\n\nIt's 'x' \\' &apos; then [in](../x.md) and don't stop.\n"
	html := render(t, src, Env{Refuses: refuses})
	expectIn(t, html, `<code>&lt;a href=&#39;</code>`, `<a href="../x.md">in</a>`, "stop.</p>")
	expectNot(t, html, "'")
}
