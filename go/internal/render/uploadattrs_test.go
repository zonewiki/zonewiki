package render

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// uploadAttrsResolve: an Env.Uploads that takes every link starting with
// _assets/ for an upload of the space dev.
func uploadAttrsResolve(href string) (string, bool) {
	name, ok := strings.CutPrefix(href, "_assets/")
	if !ok {
		return "", false
	}
	return "/uploads/dev/" + name, true
}

// The links in raw HTML's src, href, poster and srcset are resolved where
// the browser reads them as those attributes, and nowhere else.
func TestUploadAttrsResolveRawHTMLLinks(t *testing.T) {
	cases := []struct{ src, want string }{
		{`<img src="_assets/a.png">`, `<img src="/uploads/dev/a.png">`},
		{`text <img src="_assets/a.png"> inline`, `text <img src="/uploads/dev/a.png"> inline`},
		// Character references, as the browser decodes them.
		{`<img src="&#95;assets/a.png">`, `<img src="/uploads/dev/a.png">`},
		{`<img src="&#x5F;assets/a.png">`, `<img src="/uploads/dev/a.png">`},
		{`<img src="&lowbar;assets/a.png">`, `<img src="/uploads/dev/a.png">`},
		{`<img src="&#95assets/a.png">`, `<img src="/uploads/dev/a.png">`},
		{`<img src=" _assets/a.png ">`, `<img src=" /uploads/dev/a.png ">`},
		// Unquoted and single-quoted values, names in other case.
		{`<img src=_assets/a.png alt=x>`, `<img src=/uploads/dev/a.png alt=x>`},
		{`<img src='_assets/a.png'>`, `<img src='/uploads/dev/a.png'>`},
		{`<IMG SRC="_assets/a.png">`, `<IMG SRC="/uploads/dev/a.png">`},
		{`<video Poster="_assets/p.png" sRc='_assets/v.mp4'></video>`, `<video Poster="/uploads/dev/p.png" sRc='/uploads/dev/v.mp4'></video>`},
		{`<a HREF = "_assets/a.pdf">x</a>`, `<a HREF = "/uploads/dev/a.pdf">x</a>`},
		{"<img\nsrc=\"_assets/a.png\"/>", "<img\nsrc=\"/uploads/dev/a.png\"/>"},
		{"<div>\n<img/src=\"_assets/a.png\">", `<img/src="/uploads/dev/a.png">`},
		// srcset: each URL, its descriptors kept.
		{`<img srcset="_assets/a.png 1x, _assets/b.png 2x, https://x.example/c.png 3x">`,
			`<img srcset="/uploads/dev/a.png 1x, /uploads/dev/b.png 2x, https://x.example/c.png 3x">`},
		{`<img srcset="_assets/a.png,, _assets/b.png 640w">`, `<img srcset="/uploads/dev/a.png,, /uploads/dev/b.png 640w">`},
		// A comma inside a URL is the URL's.
		{`<img srcset="_assets/a.png,_assets/b.png 640w">`, `<img srcset="_assets/a.png,_assets/b.png 640w">`},
		{`<img srcset="_assets/a.png 1x (y, _assets/b.png), _assets/c.png">`,
			`<img srcset="/uploads/dev/a.png 1x (y, _assets/b.png), /uploads/dev/c.png">`},
		{`<img srcset="&#95;assets/a.png&#32;2x">`, `<img srcset="/uploads/dev/a.png&#32;2x">`},
		// A reference without its ";" before the link would eat the URL.
		{`<img srcset="x.png 1x&#44_assets/a.png">`, `<img srcset="x.png 1x&#44_assets/a.png">`},
		// A tab or line break the browser drops from the URL: left as written.
		{`<img src="_assets/a&#9;b.png">`, `<img src="_assets/a&#9;b.png">`},
		{`<img src="_assets/a&#10;b.png">`, `<img src="_assets/a&#10;b.png">`},
		// What only looks like the attribute, inside another's value or
		// under another name.
		{`<img title="src=_assets/a.png" alt='href="_assets/a.png"'>`, `<img title="src=_assets/a.png" alt='href="_assets/a.png"'>`},
		{"<div>\n<img a=b' src=_assets/a.png>", `<img a=b' src=/uploads/dev/a.png>`},
		{`<img title='x" src="_assets/a.png'>`, `<img title='x" src="_assets/a.png'>`},
		{`<img data-src="_assets/a.png" srcx="_assets/a.png">`, `<img data-src="_assets/a.png" srcx="_assets/a.png">`},
		{`<img src>_assets/a.png`, `<img src>_assets/a.png`},
		// Not upload links, or not tags.
		{`<a href="https://x.example/_assets/a.png">x</a> <a href="#n">n</a>`, `<a href="https://x.example/_assets/a.png">x</a> <a href="#user-content-n">n</a>`},
		{`<!-- <img src="_assets/a.png"> -->`, `<!-- <img src="_assets/a.png"> -->`},
		{"<div>\na </img src=\"_assets/a.png\"> b", `a </img src="_assets/a.png"> b`},
		{"<div>\n<style>\n<img src=\"_assets/a.png\">\n</style>\n<img src=\"_assets/b.png\">\n</div>\n",
			"<div>\n<style>\n<img src=\"_assets/a.png\">\n</style>\n<img src=\"/uploads/dev/b.png\">\n</div>\n"},
		// Read before defusing: a <textarea>'s text holds no tags, and a
		// <script>'s src is resolved, then the tag defused.
		{"<div>\n<textarea><img src=\"_assets/a.png\"></textarea>\n</div>\n", "&lt;textarea><img src=\"_assets/a.png\">&lt;/textarea>"},
		{`<script src="_assets/a.js"></script>`, `&lt;script src="/uploads/dev/a.js">&lt;/script>`},
	}
	for _, c := range cases {
		got := render(t, c.src, Env{Uploads: uploadAttrsResolve})
		expectIn(t, got, c.want)
		if strings.Contains(c.src, "_assets/") && !strings.Contains(got, "/uploads/") {
			if plain := render(t, c.src, Env{}); plain != got {
				t.Errorf("%q: nothing resolved, yet not as without Uploads:\n%s\n%s", c.src, got, plain)
			}
		}
	}
}

// With NoStyle a <style> is text, yet the rewriter reads the bytes before
// defusing, so what the <style> held stays as written (a broken image at
// worst), and the <style> stays text.
func TestUploadAttrsKeepNoStyle(t *testing.T) {
	got := render(t, "<div>\n<style>\n<img src=\"_assets/a.png\">\n</style>\n</div>\n", Env{Uploads: uploadAttrsResolve, NoStyle: true})
	expectIn(t, got, "&lt;style>", "&lt;/style>", `<img src="_assets/a.png">`)
	expectNot(t, got, "<style")
}

// A URL is written escaped, and only where its bytes can open or end
// nothing in the tag; else the link stays as written.
func TestUploadAttrsWriteOnlySafeURLs(t *testing.T) {
	to := func(url string) func(string) (string, bool) {
		return func(string) (string, bool) { return url, true }
	}
	for _, c := range []struct{ url, src, want string }{
		{"/uploads/dev/q.png?a=1&b=2", `<img src="_assets/q.png">`, `<img src="/uploads/dev/q.png?a=1&amp;b=2">`},
		{`/u/a"b.png`, `<img src="_assets/q.png">`, `<img src="_assets/q.png">`},
		{`/u/a b.png`, `<img src=_assets/q.png>`, `<img src=_assets/q.png>`},
		{`/u/a>b.png`, `<img src=_assets/q.png>`, `<img src=_assets/q.png>`},
		{`/u/a--`, `<img src=_assets/q.png>`, `<img src=_assets/q.png>`},
		{`/u/a]`, `<img src=_assets/q.png>`, `<img src=_assets/q.png>`},
		{`/u/a!`, `<img src=_assets/q.png>`, `<img src=_assets/q.png>`},
		// Ending in an attribute's name defuseHTML renames, before " =".
		{`/u/srcdoc`, `<img srcset="_assets/q.png =x">`, `<img srcset="_assets/q.png =x">`},
		{`/u/ping`, `<img srcset="_assets/q.png =x">`, `<img srcset="_assets/q.png =x">`},
		{`/u/id`, `<img srcset="_assets/q.png =x">`, `<img srcset="_assets/q.png =x">`},
		{`/u/name`, `<img srcset="_assets/q.png =x">`, `<img srcset="_assets/q.png =x">`},
		{`/u/for`, `<img srcset="_assets/q.png =x">`, `<img srcset="_assets/q.png =x">`},
		{`/u/a,b.png`, `<img srcset="_assets/q.png 2x">`, `<img srcset="_assets/q.png 2x">`},
		{`/u/a,b.png`, `<img src="_assets/q.png">`, `<img src="/u/a,b.png">`},
		{`/u/x id=y`, `<img src="_assets/q.png">`, `<img src="_assets/q.png">`},
		{`/u/x/id=y`, `<img src="_assets/q.png">`, `<img src="_assets/q.png">`},
		{``, `<img src="_assets/q.png">`, `<img src="_assets/q.png">`},
		// The link's own bytes: a quote or "<" in an unquoted value.
		{"/u/a.png", "<div>\n<img src=_assets/q\"x.png>", `<img src=_assets/q"x.png>`},
	} {
		expectIn(t, render(t, c.src, Env{Uploads: to(c.url)}), c.want)
	}
	// A tag that runs to the raw HTML's end is the browser's to finish.
	if got := string(resolveUploadAttrs([]byte(`<img src="_assets/a.png"`), uploadAttrsResolve, nil)); got != `<img src="_assets/a.png"` {
		t.Errorf("unclosed tag: %s", got)
	}
}

// A chunk of raw HTML is read alone, while the browser goes on from the
// chunk before: here still in an iframe's title, so the srcset's quote
// ends it and the URL's words become the iframe's attributes. Defusing
// runs on what the rewriter wrote, so a srcdoc, ping or id it spells
// is renamed (or the link stays as written), never let through.
//
// This test passes with the old order too; the order (defusing last) is
// pinned by the textarea and NoStyle tests above.
func TestUploadAttrsAcrossChunksStayDefused(t *testing.T) {
	unrenamed := regexp.MustCompile(`(?i)(^|[^-])(srcdoc|ping)[\t\n\f\r ]*=|(^|[\t\n\f\r /"'])id[\t\n\f\r ]*=[\t\n\f\r ]*[^u\t\n\f\r ]`)
	for _, word := range []string{"&#115;rcdoc", "&#112;ing", "&#105;d"} {
		src := "<iframe title=\"\n\n<img srcset=\"_assets/a.png?/" + word +
			" =&lt;form method=post action=/delete/x&gt;&lt;button&gt;Go&lt;/button&gt;\">\n"
		for _, uploads := range []func(string) (string, bool){uploadAttrsResolve, nil} {
			if got := render(t, src, Env{Uploads: uploads}); unrenamed.MatchString(got) {
				t.Errorf("%s: let through:\n%s", word, got)
			}
		}
	}
}

// The browser's tokenizer, as the rewriter follows it in the bytes: past
// comments, bogus comments, end tags and the text of elements that hold no
// tags; markup that runs to the raw HTML's end ends the rewriting.
func TestUploadAttrsReadTagsAsTheBrowser(t *testing.T) {
	const a, b = "/uploads/dev/a.png", "/uploads/dev/b.png"
	for _, c := range []struct{ raw, want string }{
		{"<!x><img src=_assets/a.png>", "<!x><img src=" + a + ">"},
		{"<?x?><img src=_assets/a.png>", "<?x?><img src=" + a + ">"},
		{"</><img src=_assets/a.png>", "</><img src=" + a + ">"},
		{"< img src=_assets/a.png>", "< img src=_assets/a.png>"},
		{"<!--><img src=_assets/a.png>", "<!--><img src=" + a + ">"},
		{"<!---><img src=_assets/a.png>", "<!---><img src=" + a + ">"},
		{"<!-- x --!><img src=_assets/a.png>", "<!-- x --!><img src=" + a + ">"},
		{"<!-- x --!> --><img src=_assets/a.png>", "<!-- x --!> --><img src=" + a + ">"},
		{"<!-- x <img src=_assets/a.png>", "<!-- x <img src=_assets/a.png>"},
		{"<!x <img src=_assets/a.png", "<!x <img src=_assets/a.png"},
		{"<title><img src=_assets/a.png></titlex></title ><img src=_assets/b.png>",
			"<title><img src=_assets/a.png></titlex></title ><img src=" + b + ">"},
		{"<TITLE><img src=_assets/a.png></Title><img src=_assets/b.png>", "<TITLE><img src=_assets/a.png></Title><img src=" + b + ">"},
		{"<title><img src=_assets/a.png>", "<title><img src=_assets/a.png>"},
		{"<plaintext></plaintext><img src=_assets/a.png>", "<plaintext></plaintext><img src=_assets/a.png>"},
		{`<img src=_assets/a.png alt="x`, `<img src=_assets/a.png alt="x`},
		{`<img alt=x src=_assets/a.png`, `<img alt=x src=_assets/a.png`},
		{`<img src=`, `<img src=`},
		{`<img src= > <img src="  "><img src=_assets/a.png>`, `<img src= > <img src="  "><img src=` + a + ">"},
		{`<img src="_assets/a.png"<`, `<img src="_assets/a.png"<`},
	} {
		if got := string(resolveUploadAttrs([]byte(c.raw), uploadAttrsResolve, nil)); got != c.want {
			t.Errorf("%q:\n got %q\nwant %q", c.raw, got, c.want)
		}
	}
}

// Raw HTML's resolved links go into Env.Links as their URLs, so the
// page's Files (pageFiles) see the upload; links left as written don't.
func TestUploadAttrsAddTheirLinks(t *testing.T) {
	var links []string
	render(t, "![a](x.png) <img src=\"_assets/a.png\" srcset=\"_assets/b.png 2x, c.png 3x\"> <a href=\"y.pdf\">y</a>\n",
		Env{Uploads: uploadAttrsResolve, Links: &links})
	if want := []string{"x.png", "/uploads/dev/a.png", "/uploads/dev/b.png"}; !slices.Equal(links, want) {
		t.Errorf("links: %q, want %q", links, want)
	}
}

// An attribute's character references, as a browser decodes them: a named
// one without ";" only an old name whole, not before "=".
func TestUploadAttrsDecodeAsTheBrowser(t *testing.T) {
	for _, c := range []struct{ raw, want string }{
		{"&#95;a", "_a"}, {"&#95a", "_a"}, {"&#x5f;", "_"}, {"&#X5F", "_"}, {"&#32abc", " abc"},
		{"&#;", "&#;"}, {"&#xg;", "&#xg;"}, {"&#0;", "\uFFFD"},
		{"&amp;", "&"}, {"&amp", "&"}, {"&amp=1", "&amp=1"}, {"&ampx", "&ampx"},
		{"&copy;", "©"}, {"&copyx;", "&copyx;"}, {"&hellip;", "…"}, {"&hellip", "&hellip"},
		{"&semi;", ";"}, {"&nope;", "&nope;"}, {"a&", "a&"}, {"&&lt;", "&<"},
		{"&#9", "\t"}, {"&#4294967391;", "\uFFFD"}, {"&#x10FFFF;", "\U0010FFFF"}, {"&#x110000", "\uFFFD"},
		{"&#xD800;", "\uFFFD"}, {"&#128;", "€"}, {"&#x0000000041;", "A"}, {"&fjlig;", "fj"}, {"&fjlig", "&fjlig"},
	} {
		got, at := decodeAttr([]byte(c.raw))
		if got != c.want || len(at) != len(got)+1 || at[len(got)] != len(c.raw) {
			t.Errorf("decodeAttr(%q) = %q %v, want %q", c.raw, got, at, c.want)
		}
	}
	if _, at := decodeAttr([]byte("&#32abc")); !slices.Equal(at, []int{0, 4, 5, 6, 7}) {
		t.Errorf("offsets: %v", at)
	}
}

// uploadAttrsSyntax: the bytes of s that open or end something in HTML's
// tags (quotes, "<", ">", backtick, spaces and controls), in order.
func uploadAttrsSyntax(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if attrSyntaxByte(s[i]) {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// FuzzUploadAttrs: resolving raw HTML's links adds no tag or attribute,
// whatever the text and whatever URL the links resolve to (one URL, or
// one made of the link itself): the bytes that make tags and attributes
// are those of the render without, in the same order, as many tags start,
// and no more comments or CDATA sections close. Where nothing resolves,
// or only to URLs that can't be written (ending in "!"), the render is
// the one without Uploads, byte for byte.
func FuzzUploadAttrs(f *testing.F) {
	for _, s := range []string{
		`<img src="_assets/a.png">`, `<img srcset="a.png 1x, b.png 2x">`, `x <a href=a&#95;b>y</a>`,
		`<img title='src="x"' src=y>`, `<!-- <img src=x> --><img src=y>`, "<style><img src=x></style>",
		"<div\nsrc=x>\n\n<img src='a", `<video poster=x src=y>`, `<img srcset="a 1x&#44b">`,
		"<iframe title=\"\n\n<img srcset=\"a?/&#115;rcdoc =&lt;form&gt;\">", "<div><!--\n\n<img src=x->",
	} {
		f.Add(s)
	}
	resolving := []func(string) (string, bool){
		func(string) (string, bool) { return "/uploads/dev/a.png", true },
		func(href string) (string, bool) { return "/uploads/dev/" + href, true },
		func(href string) (string, bool) { return "/uploads/dev/" + href + "/x", true },
	}
	unwritable := []func(string) (string, bool){
		func(string) (string, bool) { return "", false },
		func(href string) (string, bool) { return "/uploads/dev/" + href + "!", true },
	}
	f.Fuzz(func(t *testing.T, src string) {
		for _, inline := range []bool{false, true} {
			plain := Markdown(src, &Env{}, inline)
			for _, uploads := range unwritable {
				if got := Markdown(src, &Env{Uploads: uploads}, inline); got != plain {
					t.Fatalf("nothing resolved, yet changed:\n%q\n%q", got, plain)
				}
			}
			for _, uploads := range resolving {
				uploadAttrsSame(t, Markdown(src, &Env{Uploads: uploads}, inline), plain)
			}
		}
		plain := string(defuseHTML([]byte(src)))
		for _, uploads := range resolving {
			uploadAttrsSame(t, string(defuseHTML(resolveUploadAttrs([]byte(src), uploads, nil))), plain)
		}
	})
}

// uploadAttrsSame: got has the tags and attributes of plain, no more, and
// closes no more comments or CDATA sections.
func uploadAttrsSame(t *testing.T, got, plain string) {
	t.Helper()
	if uploadAttrsSyntax(got) != uploadAttrsSyntax(plain) {
		t.Fatalf("syntax changed:\n%q\n%q", got, plain)
	}
	if g, p := len(htmlTagRE.FindAllString(got, -1)), len(htmlTagRE.FindAllString(plain, -1)); g != p {
		t.Fatalf("%d tags, not %d:\n%q\n%q", g, p, got, plain)
	}
	for _, end := range []string{"-->", "--!>", "]]>"} {
		if g, p := strings.Count(got, end), strings.Count(plain, end); g > p {
			t.Fatalf("%d %s, not %d:\n%q\n%q", g, end, p, got, plain)
		}
	}
}
