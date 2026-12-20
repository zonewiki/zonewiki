package render

import (
	"path"
	"regexp"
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
			html := render(t, src+"\n", Env{Refuses: refuses, NoStyle: noStyle})
			if strings.Contains(html, "main/x") {
				t.Errorf("NoStyle %v: %q rendered a refused href:\n%s", noStyle, src, html)
			}
			expectBlankedRPS(t, render(t, src+"\n", Env{NoStyle: noStyle}), html, refuses)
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
				html := render(t, src, env)
				if strings.Contains(html, "main/x") {
					t.Errorf("NoStyle %v: %q rendered a refused href:\n%s", env.NoStyle, src, html)
				}
				plain := env
				plain.Refuses = nil
				expectBlankedRPS(t, render(t, src, plain), html, refuses)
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
	// after it), what is left of two renders holds no href to blank: what
	// may go on past the end is blanked, a name too ("href" whole; a part
	// of the name, "h" to "hre", stays as written).
	for _, c := range [][2]string{
		{`<a href="../ma`, `in/x">`}, {`<a href=`, `../main/x>`}, {`<a href `, `=../main/x>`},
		{`<a href="../main/x`, `">`},
		{`<a title="href=`, `../main/x">`}, {`<a href="x href='`, `" ../main/x'>`},
	} {
		a, b := dropRefusedHrefs([]byte(c[0]), refuses), dropRefusedHrefs([]byte(c[1]), refuses)
		if both := string(a) + string(b); string(dropRefusedHrefs([]byte(both), refuses)) != both {
			t.Errorf("%q then %q: %q holds a refused href", c[0], c[1], both)
		}
	}
}

// A refused href is blanked in place, so it joins what was before it to
// what follows into nothing: every quote, "=" and space stays where it
// was, and an href that overlaps it is blanked whole. An HTML block
// renders the same, with no live defused markup.
func TestRefusedLinksBlankJoinsNoHref(t *testing.T) {
	t.Parallel()
	refuses := func(href string) bool { return strings.HasPrefix(href, "../") }
	for _, c := range [][2]string{
		{`<a href="href='../a"b'../main/z">z</a>`, `<a ____="____='__/_"_'../main/z">z</a>`},
		{`<a href=href="../a b"../main/z>z</a>`, `<a ____=____="__/_ _"../main/z>z</a>`},
		{`<a href= href='../a'../main/z>z</a>`, `<a ____= ____='__/_'__/____/_>z</a>`},
		{`<a href href='../a'=../main/z>z</a>`, `<a href ____='__/_'=../main/z>z</a>`},
		{`<a hre href='../a'f=../main/z>z</a>`, `<a hre ____='__/_'f=../main/z>z</a>`},
		{`<a title="h" href='../a'ref=../main/z>z</a>`, `<a title="h" ____='__/_'ref=../main/z>z</a>`},
		{`<a href="x href='../a"b' href="../main/z">z</a>`, `<a ____="_ ____='__/_"_' ____="__/____/_">z</a>`},
	} {
		out := string(dropRefusedHrefs([]byte(c[0]), refuses))
		if out != c[1] {
			t.Errorf("%q: %q; want %q", c[0], out, c[1])
		}
		expectBlankedRPS(t, c[0], out, refuses)
		h := render(t, "<div>\n"+c[0]+"\n</div>\n", Env{Refuses: refuses})
		expectIn(t, h, c[1])
		expectNoLiveDefusedRPS(t, h)
		// Inline, goldmark takes none of them for raw HTML: text.
		expectNoLiveDefusedRPS(t, render(t, "y "+c[0]+"\n", Env{Refuses: refuses}))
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

// liveDefusedRPS: a tag defuse makes text, or an attribute it renames
// (srcdoc, ping), as a browser would read it live; liveIDRPS: an
// attribute whose value defuse prefixes with user-content- (id, name,
// for; an SVG href or a CSS url() to a "#"), its match holding the
// value's start.
var (
	liveDefusedRPS = regexp.MustCompile(`(?i)<(?:form|input|style|script|meta|base|link)[\t\n\f\r />]|[\t\n\f\r /"'](?:srcdoc|ping)[\t\n\f\r ]*=`)
	liveIDRPS      = regexp.MustCompile(`(?i)[\t\n\f\r /"'](?:id|name|for)[\t\n\f\r ]*=[\t\n\f\r ]*["']?|[\t\n\f\r /"'](?:xlink:)?href[\t\n\f\r ]*=[\t\n\f\r ]*["']?[\t\n\f\r ]*#|url\([\t\n\f\r ]*["']?[\t\n\f\r ]*#`)
)

// expectNoLiveDefusedRPS: html holds no liveDefusedRPS markup, and every
// liveIDRPS value starts with user-content-. The inputs hold no such text
// outside tags (nor an <a href="#…">), so a match is one in tag position.
func expectNoLiveDefusedRPS(t *testing.T, html string) {
	t.Helper()
	if m := liveDefusedRPS.FindString(html); m != "" {
		t.Errorf("live defused markup %q in\n%s", m, html)
	}
	for _, m := range liveIDRPS.FindAllStringIndex(html, -1) {
		if !strings.HasPrefix(html[m[1]:], "user-content-") {
			t.Errorf("live id, name, for or # reference %q in\n%s", html[m[0]:m[1]], html)
		}
	}
}

// expectBlankedRPS: out is in with its refused hrefs blanked: as long,
// each byte as in or "_", each one that is structure in some HTML context
// (ASCII whitespace, "<", ">", quotes, backtick, "=", "/") as in, and no
// href left that refuses refuses.
func expectBlankedRPS(t *testing.T, in, out string, refuses func(string) bool) {
	t.Helper()
	if len(out) != len(in) {
		t.Errorf("%q blanked to %q: length %d, not %d", in, out, len(out), len(in))
		return
	}
	for i := range len(in) {
		structure := strings.IndexByte(" \t\n\f\r<>\"'`=/", in[i]) >= 0
		if out[i] != in[i] && (out[i] != '_' || structure) {
			t.Errorf("%q blanked to %q: byte %d, %q, became %q", in, out, i, in[i], out[i])
			return
		}
	}
	if string(dropRefusedHrefs([]byte(out), refuses)) != out {
		t.Errorf("%q blanked to %q, which holds a refused href", in, out)
	}
}

// refusesOutsideDevRPS: a refuser for a page at spaces/dev/notes/p that
// refuses a relative link leaving spaces/dev, as RefusesHref does.
func refusesOutsideDevRPS(href string) bool {
	if strings.Contains(href, ":") || strings.HasPrefix(href, "/") || strings.HasPrefix(href, "#") {
		return false
	}
	return !strings.HasPrefix(path.Join("spaces/dev/notes", href)+"/", "spaces/dev/")
}

// blankedRPS: c[0] rendered in an HTML block in a note (NoStyle) with
// refusesOutsideDevRPS, which holds c[1] and is the render without
// Refuses blanked (expectBlankedRPS).
func blankedRPS(t *testing.T, c [2]string) string {
	t.Helper()
	src := "<div>\n" + c[0] + "\n</div>\n"
	h := render(t, src, Env{Refuses: refusesOutsideDevRPS, NoStyle: true})
	expectIn(t, h, c[1])
	expectBlankedRPS(t, render(t, src, Env{NoStyle: true}), h, refusesOutsideDevRPS)
	return h
}

// A blanked href keeps every byte that is structure in place, so it
// rebuilds no tag defuse made text, nor an attribute it renamed or whose
// value it prefixed: not across the name ("fohref=…r="), not across an
// "=" after it ("forhref=…=x"), and not with an attribute named "=id",
// which defuse rightly leaves (review5 N1).
func TestRefusedLinksBlankRebuildsNoDefusedMarkup(t *testing.T) {
	t.Parallel()
	const y, b = `href="../../main/y"`, `____="__/__/____/_"`
	for _, c := range [][2]string{
		{`<` + y + `form method=post action="/delete/dev/p"><` + y + `input type=submit value=Go>`,
			`<` + b + `form method=post action="/delete/dev/p"><` + b + `input type=submit value=Go>`},
		{`<` + y + `style>b{}`, `<` + b + `style>b{}`},
		{`<` + y + `script>x()`, `<` + b + `script>x()`},
		{`<` + y + `meta http-equiv=refresh content="0;url=/x">`, `<` + b + `meta http-equiv=refresh`},
		{`<` + y + `base href="/x/">`, `<` + b + `base href="/x/">`},
		{`<` + y + `link rel=stylesheet href="/x.css">`, `<` + b + `link rel=stylesheet href="/x.css">`},
		{`<label fo` + y + `r=task-add-btn>l</label>`, `<label fo` + b + `r=task-add-btn>`},
		{`<b i` + y + `d=x>b</b>`, `<b i` + b + `d=x>`},
		{`<iframe srcdoc` + y + `="<b>x</b>"></iframe>`, `<iframe srcdoc` + b + `="<b>x</b>">`},
		{`<a pi` + y + `ng=/x>a</a>`, `<a pi` + b + `ng=/x>`},
		{`<a hrefhref="../../q"=../../main/z>y</a>`, `<a href____="__/__/_"=../../main/z>y</a>`},
		{`<iframe srcdoc href="../../q" ="<b>x</b>"></iframe>`, `<iframe srcdoc ____="__/__/_" ="<b>x</b>">`},
		{`<label forhref="../../q"=task-add-btn>l</label>`, `<label for____="__/__/_"=task-add-btn>`},
		{`<b idhref="../../q"=x>b</b>`, `<b id____="__/__/_"=x>`},
		{`<b href=../../q =id=task-add-btn>b</b>`, `<b ____=__/__/_ =id=task-add-btn>`},
		{`<label href=../../q =for=task-add-btn>l</label>`, `<label ____=__/__/_ =for=task-add-btn>`},
		{`<b xhref=../../q =name=x>b</b>`, `<b x____=__/__/_ =name=x>`},
		{`<svg><use href=../../q =href=#modal /></svg>`, `<use ____=__/__/_ =href=#modal />`},
		{`<svg><use href=../../q =xlink:href=#modal /></svg>`, `<use ____=__/__/_ =xlink:href=#modal />`},
	} {
		h := blankedRPS(t, c)
		expectNoLiveDefusedRPS(t, h)
		expectNot(t, h, "main/y", `"../../q"`)
	}
}

// A blanked href inside a CSS url( keeps its space, so a "#x" after it
// stays a bad URL's, not a reference to Zonewiki's own element, which
// defuse had not prefixed (review5 N2).
func TestRefusedLinksBlankInURLRebuildsNoReference(t *testing.T) {
	t.Parallel()
	for _, c := range [][2]string{
		{`<b style="clip-path:url(href=../../q #modal)">b</b>`, `url(____=__/__/_ #modal)`},
		{`<b style="clip-path:url('href=../../q #modal')">b</b>`, `url('____=__/__/_ #modal')`},
		{`<b style="clip-path:url(href=../../q =#modal)">b</b>`, `url(____=__/__/_ =#modal)`},
	} {
		blankedRPS(t, c)
	}
}

// A blanked href keeps its quotes, so the attributes after it group as
// they did: a quote after "title=" stays inside title's unquoted value,
// and the tag ends where it did, an href=#modal after it text (review5
// N3; defuse prefixes it all the same). An href overlapping a blanked one is blanked whole, its
// value never read otherwise.
func TestRefusedLinksBlankKeepsGrouping(t *testing.T) {
	t.Parallel()
	for _, c := range [][2]string{
		{`<svg><use title=href="../..href=../../q '" >' href=#modal /></svg>`,
			`<use title=____="__/______=__/__/_ '" >' href=#user-content-modal />`},
		{`<b title=href=../../q"x">b</b>`, `<b title=____=__/__/_"_">b</b>`},
		{`<a title=href=../ok'/../../../main/x>y</a>`, `<a title=____=__/__'/__/__/__/____/_>y</a>`},
		{`<a href="../..href=../../q">y</a>`, `<a ____="__/______=__/__/_">y</a>`},
		{`<a href="../x/href='../../q"' ../../../../main/z">y</a>`, `<a ____="__/_/____='__/__/_"' ../../../../main/z">y</a>`},
		{`<a href=../ok'/../../../main/x>y</a>`, `<a ____=__/__'/__/__/__/____/_>y</a>`},
	} {
		blankedRPS(t, c)
	}
	h := render(t, "[t](../ok.md \"see href=../../main/y\") then [k](../ok2.md)\n", Env{Refuses: refusesOutsideDevRPS})
	expectIn(t, h, `<a href="../ok.md" title="see ____=__/__/____/_">t</a> then <a href="../ok2.md">k</a>`)
}

// A "'" in a URL the renderer writes is %27, in an autolink's text &#39;:
// an href=' there opens no value that runs to the render's end and takes
// the links after it (review5 N4). The browser reads the same URL.
func TestRefusedLinksURLQuoteOpensNoValue(t *testing.T) {
	t.Parallel()
	const k = ` then <a href="../ok.md">k</a></p>`
	for _, c := range [][2]string{
		{"[x](href='../../q)", `<a href="href=%27../../q">x</a>`},
		{"<https://e.org/href='>", `<a href="https://e.org/href=%27" target="_blank" rel="noopener noreferrer">https://e.org/href=&#39;</a>`},
		{"https://e.org/href='", `<a href="https://e.org/href=%27" target="_blank" rel="noopener noreferrer">https://e.org/href=&#39;</a>`},
		{"![a's](../i'href='.png)", `<img src="../i%27href=%27.png" alt="a&rsquo;s" />`},
	} {
		h := render(t, c[0]+" then [k](../ok.md)\n", Env{Refuses: refusesOutsideDevRPS})
		expectIn(t, h, c[1]+k)
		expectNot(t, h, "'")
	}
}

// An inline render ends in no "</p>": its last word keeps its "h" or "hr"
// (a part of an href's name, which nothing after it in the render can end).
func TestRefusedLinksInlineEndKept(t *testing.T) {
	t.Parallel()
	for _, src := range []string{"John Smith", "a list of hr", "the hre"} {
		if got := Markdown(src, &Env{Refuses: refusesOutsideDevRPS}, true); got != src {
			t.Errorf("%q rendered %q", src, got)
		}
	}
}

// Past the budget for asking (overlapping values, long, many) every href
// goes, a permitted one too: failing closed.
func TestRefusedLinksBudgetFailsClosed(t *testing.T) {
	t.Parallel()
	never := func(string) bool { return false }
	link := " and then [in](../x.md)\n"
	expectIn(t, render(t, strings.Repeat("href=", 3)+link, Env{Refuses: never}), `<a href="../x.md">in</a>`)
	h := render(t, strings.Repeat("href=", 3000)+link, Env{Refuses: never})
	expectIn(t, h, ">in</a>")
	expectNot(t, h, "x.md")
}

// Every href or xlink:href to a "#" in raw HTML gets user-content-, of
// any element, wherever it stands: a refused href blanking a tag's first
// letter (<g → <_) or a comment's opener makes a quoted value markup, and
// a comment or a CDATA section hides a <use> from any reading of tags
// (review6 R6-1, R6-2). A link to a heading follows the same way
// (js/util.js hashTarget finds the heading from #user-content-note).
func TestRefusedLinksHashRefContextFree(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		src     string
		refuses func(string) bool
	}{
		{`<svg>href=../../q<g title="<use href=#modal />"></g></svg>`, refusesOutsideDevRPS},
		{`<svg>x href=../../q<!--<g title=">"<use href=#modal />--></svg>`, refusesOutsideDevRPS},
		{`<svg><!--<g title="--><use href=#modal /><!--">--></svg>`, nil},
		{`<svg><![CDATA[<g title="]]><use href=#modal /><g title=">"]]></svg>`, nil},
		{`<svg><![CDATA[<g title="]]><use xlink:href='&#35;modal' /><g title=">"]]></svg>`, nil},
	} {
		h := render(t, "<div>\n"+c.src+"\n</div>\n", Env{Refuses: c.refuses, NoStyle: true})
		expectIn(t, h, "#user-content-modal")
		expectNoLiveDefusedRPS(t, h)
	}
	h := render(t, "<div>\n<a href=\"#note\">n</a> <svg><a xlink:href=#note>m</a></svg>\n</div>\n", Env{})
	expectIn(t, h, `<a href="#user-content-note">n</a>`, `<a xlink:href=#user-content-note>m</a>`)
}
