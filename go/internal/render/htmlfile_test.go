package render

import (
	"strings"
	"testing"
)

func fileViews(href string) (string, bool) {
	return "/view" + href, strings.HasPrefix(href, "/uploads/")
}

// An HTML file alone in its paragraph is in its frame, at the width the
// text gives it; its label and address are text there, never markup.
func TestAnHTMLFileAloneIsInAFrame(t *testing.T) {
	var links []string
	html := render(t, "![Sales *by* month|1920](/uploads/main/report.html)\n", Env{FileView: fileViews, Links: &links})
	expectIn(t, html, `<figure class="html-file" data-width="1920"><div class="html-file-box"><iframe src="/uploads/main/report.html" title="Sales by month" sandbox referrerpolicy="no-referrer"></iframe></div>`,
		`<span class="html-file-name">Sales by month</span>`, `<a href="/view/uploads/main/report.html" title="By itself, its scripts running">Open</a>`, `<a href="/uploads/main/report.html" download>Download</a>`)
	expectNot(t, html, "<p", "<img")
	if len(links) != 1 || links[0] != "/uploads/main/report.html" {
		t.Errorf("the page's links: %q", links)
	}
	html = render(t, "![](/uploads/main/Q3.HTM?x#y)\n", Env{FileView: fileViews})
	expectIn(t, html, `<figure class="html-file"><div`, `title="Q3.HTM"`)
	html = render(t, "![a \"b' <i onclick=x>&lt;b&gt;](</uploads/main/a'\"b.html>)\n", Env{FileView: fileViews})
	expectNot(t, html, "<i ", "<b>", `a'`, `"b.html`, `b'`)
	html = render(t, "![](/uploads/main/a%20b.html)\n", Env{FileView: fileViews})
	expectNot(t, render(t, "![r](/uploads/main/r.html)\n", Env{FileView: func(string) (string, bool) { return "", true }}), "Open", `href=""`)
	expectIn(t, html, `title="a b.html"`, `<span class="html-file-name">a b.html</span>`)
}

// Beside other text, where nothing shows files, and at an address that is
// no upload's, it is a link; one on another site is what any image is.
func TestAnHTMLFileElsewhereIsALink(t *testing.T) {
	link := `<a href="/uploads/main/r.html">Sales &lt;b&gt;</a>`
	for src, env := range map[string]Env{
		"See ![Sales &lt;b&gt;](/uploads/main/r.html) here\n":          {FileView: fileViews},
		"- a\n- ![Sales &lt;b&gt;](/uploads/main/r.html)\n":            {FileView: fileViews},
		"|a|\n|-|\n|![Sales &lt;b&gt;\\|300](/uploads/main/r.html)|\n": {FileView: fileViews},
		"![Sales &lt;b&gt;|300](/uploads/main/r.html)\n":               {},
	} {
		html := render(t, src, env)
		expectIn(t, html, link)
		expectNot(t, html, "<iframe", "<img", "img-block")
	}
	expectIn(t, render(t, "![r](/other/r.html)\n", Env{FileView: fileViews}), `<p><a href="/other/r.html">r</a></p>`)
	expectIn(t, render(t, "[![r](/uploads/main/r.html)](/page/main/x)\n", Env{FileView: fileViews}), `<p><a href="/page/main/x">r</a></p>`)
	for _, unsafe := range []string{"javascript:alert(1)//a.html", " JavaScript:alert(1)//a.html", "data:text/html,a.html", "vbscript:a.html"} {
		expectNot(t, render(t, "![r](<"+unsafe+">)\n", Env{FileView: fileViews}), "<a", "<iframe")
	}
	expectIn(t, render(t, "![r](https://elsewhere.example/r.html)\n", Env{FileView: fileViews}), `class="external-image"`)
}
