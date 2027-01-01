package web

import (
	"strings"
	"testing"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
)

// shareTestSite: a link to main/plans, seen on its page roadmap, which
// shows a few files.
func shareTestSite() shareSite {
	pages := map[string]bool{"main/plans/roadmap": true, "main/plans/next": true}
	files := map[string]place.Place{}
	for _, name := range []string{"a.png", "Our plan.pdf", "Bob's (1).png", "r.html", "Scan [2] copy.png"} {
		files[name] = place.Everyone()
	}
	return shareSite{
		Rel: "main/plans/roadmap", Place: place.Everyone(), Files: files,
		Reaches: func(rel string) bool { return pages[rel] },
		PageAddr: func(rel string) string {
			return "/share/tok" + mdtext.PathURL("page", strings.TrimPrefix(rel, "main/plans/"))
		},
		FileAddr: func(name string) string { return "/share/tok" + mdtext.PathURL("file", name) + "?on=plans%2Froadmap" },
		Own:      mdtext.AddressesOf([]string{"wiki.example:5080", "notes.example"}),
	}
}

// The render alone, given a text nobody cleaned, says the planted name in
// no form a link, an address, an attribute or a style can have. This is
// the gate for what the text's own cleaning takes for code.
func TestSharedRenderPlantedNames(t *testing.T) {
	for _, src := range []string{
		// Wikilinks and embeds.
		"[[acme]] [[acme|Acme]] [[acme#s]] [[/~/acme/home/x]]", "## On [[acme]]\n\n### [[acme|Acme]]", "|a|b|\n|-|-|\n|[[acme|Acme]]|c|",
		"<div>\n[[acme|Acme]]\n</div>", "<div>\n[[acme\nx]]\n</div>", `<p title="[[acme]]">x</p>`, "![[acme]]", "[[tasks: list=acme]] [[task:acme|Acme]]",
		"\\[\\[acme]]", "`x\n[[acme]]`` y", "[a [[acme]] b](https://o.example/)",
		// Addresses that are words.
		"https://wiki.example:5080/page/acme", "<https://notes.example/page/acme>", "see /page/acme, /uploads/acme/x.pdf", "https&#58;//wiki.example/page/acme",
		"https\\://wiki.example/page/acme", "https://wiki.example/page/ü-acme", "https://wiki.example/page/a*acme*", "## https://wiki.example/page/acme",
		"[https://wiki.example/page/acme](https://wiki.example/page/acme)", "„/page/acme“ '/page/acme' —/page/acme", "[[clients/acme [old]]] [[x|Acme [1]]]", "<div title=\"[[acme [1]]]\">\n[[acme [1]]]\n</div>",
		"https://t.example/?u=https%3A%2F%2Fwiki.example%2Fpage%2Facme", "https://wiki.example/page/[[acme]]", "<https://notes.example/page/acme>https://wiki.example/page/x[[clients/x#s|Acme]]", "https://wiki.example/page/x[[clients/acme#s|Acme]]", "[[clients/*acme* [old]]]",
		// Sections the page hasn't, named after another page.
		"## [[clients/acme]]\n\n[[#clients/acme]] [[plans/roadmap#clients/acme]] [[plans/next#clients/acme]]", "## A [[acme]] b\n\n[to it](#a-acme-b) [x](next.md#acme) [x](roadmap.md#acme)",
		"## See [[#acme]]\n\n[x](#see-acme)", "- [Acme](#acme)\n\n## [[clients/acme|Acme]]\n\n<div>\n[Acme](#acme)\n</div>",
		// Targets that stay text.
		"<details>\n<summary>More</summary>\n[Offer](../clients/acme.md) [Offer](/page/acme \"Acme deal\")\n![](../_assets/acme.png)\n[r]: ../acme.md 'Acme'\n</details>",
		"[x](../clients/acme plan.md)", "[x](../clients/the *acme* plan.md)", "[x](the `acme` plan.md)",
		"<svg>\n<style>ur&#108;(&#47;page/acme)</style>\n</svg>",
		"[^1]\n\n[^1]: https://wiki.example/page/acme", "~~//wiki.example/page/acme~~",
		"[[plans/next|https://wiki.example/page/acme]]", "https://wiki.example/_assets/Our%20acme.pdf /_assets/Our acme.pdf",
		// Addresses that are targets.
		"[w](https://wiki.example/page/acme) [w](/page/acme) [w](../acme.md) [w](acme) [w](//wiki.example/acme)", "[w](/page/acme \"Acme\")", "[w][r]\n\n[r]: /page/acme 'Acme'",
		"[w](HTTPS://WIKI.EXAMPLE./page/acme) [w](https:/page/acme) [w](https:page/acme) [w](<\\\\wiki.example\\acme>)", "[w](/share/other/page/acme) [w](/share/tok/page/acme)",
		"[w](https://t.example/?u=https://wiki.example/page/acme) [w](https://t.example/?u=https%3A%2F%2Fwiki.example%2Fpage%2Facme) [w](https://t.example/?u=https%253A%252F%252Fwiki.example%252Fpage%252Facme)", "[w](ftp://wiki.example/acme) [w](x-app:acme) [w](https://a@wiki.example/acme)",
		"[w](/search?q=acme) [w](/tasks/acme) [w](/spaces/acme) [w](#/page/acme)",
		// Files: of another space, one not shown, with spaces, as a picture, as an HTML file.
		"![acme.png](/_assets/acme.png) ![acme](_assets/acme.png) ![](/spaces/acme/_assets/a.png) ![](/uploads/acme/a.png)", "[w](../_assets/Our acme.pdf) [w](/_assets/Scan [2] acme.pdf)",
		"![](../_assets/acme.html)", "![acme|300](/uploads/acme/r.html)", "![](https://notes.example/_assets/acme.html)", "![](/view/uploads/main/acme.html)",
		"[![acme](/_assets/acme.png)](/page/acme)", "## ![acme](/_assets/acme.png)",
		// Words that are only the name of what isn't shown.
		"[acme.pdf](../_assets/acme.pdf) [Our acme.pdf](../_assets/Our acme.pdf) [Acme](../acme.md) [clients/acme.md](../clients/acme.md) [`acme.md`](acme.md)", "[acme.pdf]\n\n[acme.pdf]: ../_assets/acme.pdf",
		"[acme \\[1\\].pdf](/_assets/acme%20%5B1%5D.pdf) [Bob's acme.pdf](../_assets/Bob's%20acme.pdf)", "[Our acme](../clients/our-acme.md) [Our acme](../_assets/Our%20acme.pdf)", "<a href=\"/page/acme\">acme</a>", "## [acme.pdf](../_assets/acme.pdf)",
		"[acme](https://wiki.example/page/clients/acme) [acme](http://10.0.0.2/page/acme) [acme](https://t.example/acme?u=/page/acme)",
		"<details>\n<summary>More</summary>\n[Our acme.pdf](<../_assets/Our acme.pdf>) [Our acme](<Our acme.md>)\n[acme.pdf](../_assets/acme.pdf) ![acme.png](../_assets/acme.png)\n[acme.pdf]: ../_assets/acme.pdf\n[r]:\n../acme.md\n'Acme'\n</details>",
		// Raw HTML.
		`<a href="/page/acme" title="Acme">w</a> <a href='../acme.md'>w</a> <a href=/page/acme>w</a> <a HREF = "&#47;page/acme">w</a>`, `<a href="https://wiki.example/page/acme" href="https://o.example">w</a>`,
		`<img src="/_assets/acme.png" alt="acme"> <img src=../_assets/a.png srcset="/_assets/a.png 1x, /_assets/acme.png 2x">`, `<video poster="/_assets/acme.png" src="/_assets/acme.mp4"></video>`,
		`<iframe src="/page/acme" title="acme"></iframe>`, `<iframe srcdoc="acme"></iframe>`, `<object data="/_assets/acme.pdf"></object><embed src="/_assets/acme.pdf">`,
		`<blockquote cite="/page/acme">w</blockquote><table background="/_assets/acme.png"><tr><td>w</table>`, `<q cite="https://wiki.example/page/acme">w</q>`,
		`<svg><use xlink:href="/_assets/acme.svg#x"/><image href="/_assets/acme.png"/><a href="/page/acme"><text>w</text></a><path fill="url(/_assets/acme.svg#g)"/></svg>`,
		`<p data-x="acme" data-page="/page/acme" onclick="acme" ping="/acme" title="/page/acme" id="/page/acme" class="/page/acme" aria-label="/page/acme">w</p>`,
		"<!-- acme -->", "<div>\n<!-- acme --!> w\n</div>", "<div>\nw <!-- acme\n</div>", "<div>\n<? acme ?> <!acme> </ acme>\n</div>", "<acme-x>w</acme-x>", `w <a href="/page/acme`, "<div>\n<a title='x\" href=\"/page/acme",
		`<details><summary title="[[acme]]">w</summary></details>`, "- a <pre></pre><a href=\n- =/page/acme>",
		// Styles.
		`<p style="background:url(/_assets/acme.png)">w</p> <p style="background:u\72l(/_assets/acme.png)">w</p> <p style="background:image-set('/_assets/acme.png' 1x)">w</p>`,
		"<style>\n@import '/page/acme';\n</style>", "<style>\np{background:url( \"/_assets/acme.png\" )} /* acme */\n</style>", "<style>a[href='acme.md']{color:red}</style>", "<style>p::after{content:'https://wiki.example/page/acme'}</style>",
		"<style>p{x:url(acme.png}</style>",
		// Figures, of which the page shows a drawing.
		"$\\href{https://wiki.example/page/acme}{x}$ and\n\n$$\n\\href{/page/acme}{x} % acme\n$$", "```mermaid\ngraph TD\nA[[x]] --> B\nclick A \"../acme\"\n%% acme\nC[/page/acme]\n```",
		// A tick, which the page shows with who made it.
		"- [x] w <!--t:2026-01-02T03:04:05 d:2026-01-02T03:04:05 by:acme-->\n- [x] v<!--d:2026-01-02T03:04:05 by:acme-->",
	} {
		sources := []string{src}
		if strings.Contains(src, "\n") { // a source is one line
			sources = nil
		}
		html, toc, _ := renderShared(src, sources, shareTestSite())
		if strings.Contains(strings.ToLower(html), "acme") {
			t.Errorf("%s\n%s", src, html)
		}
		for _, e := range toc {
			if strings.Contains(strings.ToLower(e.Label+e.ID), "acme") {
				t.Errorf("%s\nin the contents: %+v", src, e)
			}
		}
		// Whatever it is called: a page hidden and one never written, a file
		// kept back and one never uploaded.
		if other, _, _ := renderShared(strings.ReplaceAll(strings.ReplaceAll(src, "acme", "nosuchthing"), "Acme", "Nosuchthing"), nil, shareTestSite()); other != firstRender(src) {
			t.Errorf("%s\nanother name reads otherwise:\n%s\n%s", src, other, firstRender(src))
		}
	}
}

// firstRender: src rendered for the test's site, without sources.
func firstRender(src string) string {
	html, _, _ := renderShared(src, nil, shareTestSite())
	return html
}

// What the link reaches opens by the share's address, and the page's own
// words, code, math, files and frames are there.
func TestSharedRenderKeeps(t *testing.T) {
	const on = "?on=plans%2Froadmap"
	for src, want := range map[string]string{
		"[[plans/next|the next]] [[plans/next#A b|n]] [[plans/next/]] [[plans/next| ]]": `<a href="/share/tok/page/next" class="wikilink">the next</a> <a href="/share/tok/page/next" class="wikilink">n</a> <a href="/share/tok/page/next" class="wikilink">next</a> <a href="/share/tok/page/next" class="wikilink">next</a>`,
		"[[#Costs]]\n\n## Costs":                          `<a href="#costs" class="wikilink">Costs</a></p>` + "\n" + `<h2 id="costs">Costs</h2>`,
		"[n](next.md) [n](/page/main/plans/next#a \"t\")": `<a href="/share/tok/page/next">n</a> <a href="/share/tok/page/next" title="t">n</a>`,
		"[c](#costs) [c](roadmap.md#costs) [[roadmap]] [[plans/roadmap#Costs|c]]\n\n## Costs": `<a href="#costs">c</a> <a href="#costs">c</a> `,
		"[n](https://notes.example/page/main/plans/next)":                                     `<a href="/share/tok/page/next">n</a>`,
		"[o](https://o.example/a?b=1&c=2#d) <me@o.example>":                                   `<a href="https://o.example/a?b=1&amp;c=2#d" target="_blank" rel="noopener noreferrer">o</a> <a href="mailto:me@o.example">me@o.example</a>`,
		"![a](../_assets/a.png)":                                                              `<img src="/share/tok/file/a.png` + on + `" alt="a" loading="lazy" />`,
		"![a|300](/_assets/a.png)":                                                            `<img src="/share/tok/file/a.png` + on + `" alt="a" style="max-width:100%;width:300px" loading="lazy" />`,
		"[Our plan.pdf](../_assets/Our plan.pdf) [next.md](next.md) [a.pdf](https://o.example/a.pdf) [the acme deal](../acme.md)": `>Our plan.pdf</a> <a href="/share/tok/page/next">next.md</a> <a href="https://o.example/a.pdf" target="_blank" rel="noopener noreferrer">a.pdf</a> <a>the acme deal</a>`,
		"[p](../_assets/Our plan.pdf) [p](/uploads/main/Our%20plan.pdf)":                                                          `<a href="/share/tok/file/Our%20plan.pdf` + on + `">p</a> <a href="/share/tok/file/Our%20plan.pdf` + on + `">p</a>`,
		"![s](../_assets/Scan [2] copy.png)":                                  `<img src="/share/tok/file/Scan%20%5B2%5D%20copy.png` + on + `" alt="s" loading="lazy" />`,
		"![b](<../_assets/Bob's (1).png>)":                                    `alt="b" loading="lazy" />`,
		"![R](../_assets/r.html)":                                             `<iframe src="/share/tok/file/r.html` + on + `" title="R" sandbox="" referrerpolicy="no-referrer"></iframe></div><figcaption><span class="html-file-name">R</span><a href="/share/tok/file/r.html` + on + `" download="">Download</a></figcaption></figure>`,
		"![o](https://o.example/a.png)":                                       `<a href="https://o.example/a.png" title="An image on another site: not loaded (the external-content setting)" class="external-image" target="_blank" rel="noopener noreferrer">o</a>`,
		"`[[x]] /page/x` and\n\n```sh\ncurl https://wiki.example/page/x\n```": "<code>[[x]] /page/x</code> and</p>\n<pre><code class=\"language-sh\">curl https://wiki.example/page/x\n</code></pre>",
		"$[[1]]$ and *a* < b & \"c\"":                                         `<span class="math math-inline">[[1]]</span> and <em>a</em> &lt; b &amp; “c”`,
		"- [x] done":                                                          `<li class="task-list-item"><input class="task-list-item-checkbox" type="checkbox" disabled="" checked=""> done</li>`,
		"@anna":                                                               "<p>@anna</p>",
		`<p style="color:rgb(1,2,3);background:url(/_assets/a.png)">w</p>`: `<p style="color:rgb(1,2,3);background:url(&#34;/share/tok/file/a.png` + on + `&#34;)">w</p>`,
	} {
		if got := firstRender(src); !strings.Contains(got, want) {
			t.Errorf("%s\n got %s\nwant %s", src, got, want)
		}
	}
	if got := firstRender("![b](<../_assets/Bob's (1).png>)"); !strings.Contains(got, `<img src="/share/tok/file/Bob`) {
		t.Errorf("a file with a quote in its name: %s", got)
	}
	if got := pagefiles.UploadURL(place.Everyone(), "a.png"); got != "/_assets/a.png" {
		t.Errorf("the test's addresses are the wiki's no longer: %s", got)
	}
}

// The contents have each heading as it is shown, and the sources theirs.
func TestSharedRenderContents(t *testing.T) {
	if html, _, _ := renderShared("## Costs", []string{"[[#Costs]] [[#acme]]"}, shareTestSite()); !strings.Contains(html, `<li><a href="#costs" class="wikilink">Costs</a> <span class="another-page">(another page)</span></li>`) {
		t.Errorf("a source's links to sections: %s", html)
	}
	html, toc, _ := renderShared("# T\n\n## On [[acme]]\n\n### A `b` [w](/page/acme)\n\n## Sources\n", []string{"[w](/page/acme) [[plans/next]]"}, shareTestSite())
	expectParts(t, html, `<h2>On <span class="another-page">(another page)</span></h2>`, `<h2 id="sources-1">Sources</h2><ul><li><a>w</a> <a href="/share/tok/page/next" class="wikilink">next</a></li></ul></section>`)
	var got []string
	for _, e := range toc {
		got = append(got, e.ID+": "+e.Label)
	}
	if want := "a-b-w: A <code>b</code> w; sources: Sources; sources-1: Sources"; strings.Join(got, "; ") != want {
		t.Errorf("contents %q, want %q", strings.Join(got, "; "), want)
	}
}

func expectParts(t *testing.T, html string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(html, p) {
			t.Errorf("no %s in\n%s", p, html)
		}
	}
}
