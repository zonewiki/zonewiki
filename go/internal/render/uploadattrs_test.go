package render

import (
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
		// What only looks like the attribute, inside another's value or
		// under another name.
		{`<img title="src=_assets/a.png" alt='href="_assets/a.png"'>`, `<img title="src=_assets/a.png" alt='href="_assets/a.png"'>`},
		{"<div>\n<img a=b' src=_assets/a.png>", `<img a=b' src=/uploads/dev/a.png>`},
		{`<img title='x" src="_assets/a.png'>`, `<img title='x" src="_assets/a.png'>`},
		{`<img data-src="_assets/a.png" srcx="_assets/a.png">`, `<img data-src="_assets/a.png" srcx="_assets/a.png">`},
		{`<img src>_assets/a.png`, `<img src>_assets/a.png`},
		// Not upload links, or not tags.
		{`<a href="https://x.example/_assets/a.png">x</a> <a href="#n">n</a>`, `<a href="https://x.example/_assets/a.png">x</a> <a href="#n">n</a>`},
		{`<!-- <img src="_assets/a.png"> -->`, `<!-- <img src="_assets/a.png"> -->`},
		{"<div>\na </img src=\"_assets/a.png\"> b", `a </img src="_assets/a.png"> b`},
		{"<div>\n<style>\n<img src=\"_assets/a.png\">\n</style>\n<img src=\"_assets/b.png\">\n</div>\n",
			"<div>\n<style>\n<img src=\"_assets/a.png\">\n</style>\n<img src=\"/uploads/dev/b.png\">\n</div>\n"},
		{"<div>\n<textarea><img src=\"_assets/a.png\"></textarea>\n</div>\n", "&lt;textarea><img src=\"/uploads/dev/a.png\">&lt;/textarea>"},
		{`<script src="_assets/a.js"></script>`, `&lt;script src="_assets/a.js">&lt;/script>`},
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

// With NoStyle a <style> is text, so what it held is HTML the browser reads,
// its links resolved; the <style> stays text.
func TestUploadAttrsKeepNoStyle(t *testing.T) {
	got := render(t, "<div>\n<style>\n<img src=\"_assets/a.png\">\n</style>\n</div>\n", Env{Uploads: uploadAttrsResolve, NoStyle: true})
	expectIn(t, got, "&lt;style>", "&lt;/style>", `<img src="/uploads/dev/a.png">`)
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
	if got := string(resolveUploadAttrs([]byte(`<img src="_assets/a.png"`), uploadAttrsResolve)); got != `<img src="_assets/a.png"` {
		t.Errorf("unclosed tag: %s", got)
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
		if got := string(resolveUploadAttrs([]byte(c.raw), uploadAttrsResolve)); got != c.want {
			t.Errorf("%q:\n got %q\nwant %q", c.raw, got, c.want)
		}
	}
}

// Raw HTML's resolved links don't go into Env.Links: raw HTML adds nothing
// there, resolved or not.
func TestUploadAttrsAddNoLinks(t *testing.T) {
	var links []string
	render(t, "![a](x.png) <img src=\"_assets/a.png\">\n", Env{Uploads: uploadAttrsResolve, Links: &links})
	if !slices.Equal(links, []string{"x.png"}) {
		t.Errorf("links: %q", links)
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
// whatever the text: with every link resolved to one URL, the bytes that
// make tags and attributes are those of the render without, in the same
// order, and as many tags start; where nothing resolves the render is the
// one without Uploads, byte for byte.
func FuzzUploadAttrs(f *testing.F) {
	for _, s := range []string{
		`<img src="_assets/a.png">`, `<img srcset="a.png 1x, b.png 2x">`, `x <a href=a&#95;b>y</a>`,
		`<img title='src="x"' src=y>`, `<!-- <img src=x> --><img src=y>`, "<style><img src=x></style>",
		"<div\nsrc=x>\n\n<img src='a", `<video poster=x src=y>`, `<img srcset="a 1x&#44b">`,
	} {
		f.Add(s)
	}
	resolveAll := func(string) (string, bool) { return "/uploads/dev/a.png", true }
	none := func(string) (string, bool) { return "", false }
	f.Fuzz(func(t *testing.T, src string) {
		for _, inline := range []bool{false, true} {
			plain := Markdown(src, &Env{}, inline)
			if got := Markdown(src, &Env{Uploads: none}, inline); got != plain {
				t.Fatalf("nothing resolved, yet changed:\n%q\n%q", got, plain)
			}
			got := Markdown(src, &Env{Uploads: resolveAll}, inline)
			uploadAttrsSame(t, got, plain)
		}
		raw := string(defuseHTML([]byte(src)))
		uploadAttrsSame(t, string(resolveUploadAttrs([]byte(raw), resolveAll)), raw)
	})
}

// uploadAttrsSame: got has the tags and attributes of plain, no more.
func uploadAttrsSame(t *testing.T, got, plain string) {
	t.Helper()
	if uploadAttrsSyntax(got) != uploadAttrsSyntax(plain) {
		t.Fatalf("syntax changed:\n%q\n%q", got, plain)
	}
	if g, p := len(htmlTagRE.FindAllString(got, -1)), len(htmlTagRE.FindAllString(plain, -1)); g != p {
		t.Fatalf("%d tags, not %d:\n%q\n%q", g, p, got, plain)
	}
}
