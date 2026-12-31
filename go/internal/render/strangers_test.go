package render

import (
	"strings"
	"testing"

	"zonewiki/internal/mdtext"
)

// cleaned: html for strangers who may open and load what starts with
// "/ok", and read any words but "acme".
func cleaned(html string) (string, []TOCEntry) {
	ok := func(target string) (string, bool) { return target, strings.HasPrefix(target, "/ok") }
	words := func(s string) string { return strings.ReplaceAll(s, "acme", mdtext.AnotherPage) }
	return Strangers{Link: ok, Load: ok, Words: words, Drawn: words}.Clean(html)
}

// What a browser would read in it is written anew from the lists, with one
// reading: cleaned again it is the same.
func TestStrangersClean(t *testing.T) {
	const x = "(another page)"
	for in, want := range map[string]string{
		// Tags as the tokenizer reads them.
		`<A HREF=/ok>a</A >`:                              `<a href="/ok">a</a>`,
		`<a href='/ok'title=t>a</a>`:                      `<a href="/ok" title="t">a</a>`,
		`<a =href="/no" href = "/no">a</a>`:               `<a>a</a>`,
		`<a href="/no" href="/ok">a</a>`:                  `<a>a</a>`,
		`<a b=' href="/ok">' href="/ok/1">a</a>`:          `<a href="/ok/1">a</a>`,
		`<a href="&#47;ok&amp;b">a</a>`:                   `<a href="/ok&amp;b">a</a>`,
		`<a href="/ok" title="&quot;><img src=/no>">a`:    `<a href="/ok" title="&#34;&gt;&lt;img src=/no&gt;">a`,
		`<a href="/no" title="t">a</a>`:                   `<a>a</a>`,
		`a<a href="/ok`:                                   `a`,
		`a<a href=/ok`:                                    `a`,
		"a < b & c &lt;i&gt; <3 <":                        "a &lt; b &amp; c &lt;i&gt; &lt;3 &lt;",
		`a<!-- <b> -->b<!-->c<!--->d<!-- x --!>e<!-- f`:   `abcde`,
		`a<!doctype x>b<?x?>c</ x>d</>e<! f`:              `abcde`,
		`<b>a</b><br/><br><script>s</script><x-y>z</x-y>`: `<b>a</b><br /><br>sz`,
		`<svg viewBox="0 0 1 1"><path d="M0"/><g/></svg>`: `<svg viewbox="0 0 1 1"><path d="M0" /><g /></svg>`,
		// Attributes on no list, and those that load.
		`<p onclick=a data-x=b style="color:red" action=/ok>a</p>`: `<p style="color:red">a</p>`,
		`<img src=/no alt=n>`: anImage,
		`<img alt=n>`:         anImage,
		`<img src=/ok srcset="/ok/1 1x, /ok/2 2x">`:                                   `<img src="/ok" srcset="/ok/1 1x, /ok/2 2x">`,
		`<img src=/ok srcset="/ok/1 1x, /no 2x">`:                                     `<img src="/ok">`,
		`<video src=/ok poster=/no controls></video>`:                                 `<video src="/ok" controls=""></video>`,
		`<iframe src=/ok title=t sandbox="allow-scripts">a</iframe>`:                  `<iframe src="/ok" title="t" sandbox="" referrerpolicy="no-referrer"></iframe>a`,
		`<iframe src=/no></iframe><iframe></iframe>`:                                  ``,
		`<use href="#a"/><use xlink:href="/ok#a"/><use href="#acme"/>`:                `<use href="#a" /><use /><use />`,
		`<image href="/ok"/><image xlink:href="/no"/>`:                                `<image href="/ok" /><image />`,
		`<input class="task-list-item-checkbox" type="checkbox" checked="checked" />`: `<input class="task-list-item-checkbox" type="checkbox" disabled="" checked="">`,
		`<p id="user-content-a"></p><p id="acme"></p>`:                                `<p id="user-content-a"></p><p></p>`,
		// Words, and code as it is.
		`acme <b title="acme">acme</b>`:                             x + ` <b title="` + x + `">` + x + `</b>`,
		`<code>acme</code> <pre><code>acme`:                         `<code>acme</code> <pre><code>acme`,
		`<code>a<b>acme</b></code>`:                                 `<code>a<b>` + x + `</b></code>`,
		`<span class="math math-inline">a\%b_c % secret</span>acme`: `<span class="math math-inline">a\%b_c </span>` + x,
		`<div class="math">acme</div>`:                              `<div class="math">` + x + `</div>`,
		"<pre><code class=\"language-mermaid\">%%{init: {}}%%\n%% secret\nA[[b]] --&gt; acme\nclick A \"../secret\"\n  link A: b @ ../secret\nlink --&gt; B\n</code></pre>": "<pre><code class=\"language-mermaid\">%%{init: {}}%%\n\nA[[b]] --&gt; " + x + "\n\n\nlink --&gt; B\n</code></pre>",
		`<a href=/ok>acme</a>ü-plan, x`: `<a href="/ok">` + x + `</a> x`,
		`acme<em>/b</em>c d`:            x + `<em></em> d`,
		`acme</p>c`:                     x + `</p>c`,
		`acme<em>. b</em>`:              x + `<em>. b</em>`,
		// Styles.
		`<style>p{color:rgb(1,2,3)} /* acme */ @media (min-width:1px){b{fill:url(#a)}}</style>a`: `<style>p{color:rgb(1,2,3)}   @media (min-width:1px){b{fill:url("#a")}}</style>a`,
		`<style>p{background:url( '/ok' ),url(/no)}</style>`:                                     `<style>p{background:url("/ok"),none}</style>`,
		`<style>@import "/ok";</style>a`:                                                         `a`,
		`<style>p{b:image-set("/no" 1x)}</style>a`:                                               `a`,
		`<style>p{b:u\72l(/no)}</style>a`:                                                        `a`,
		`<style>[href="/no"]{}</style>a`:                                                         `a`,
		`<style>p{b:url(/no}</style>a`:                                                           `a`,
		`<style>p::after{content:"acme"}</style>a`:                                               `a`,
		`<style>p{}</styles><b></STYLE >a`:                                                       `a`,
		`a<style>p{}`:                                                                            `a`,
		`<path fill="url(/no#a)" stroke="url(#b)"/>`:                                             `<path fill="none" stroke="url(&#34;#b&#34;)" />`,
	} {
		got, _ := cleaned(in)
		if got != want {
			t.Errorf("%s\n got %s\nwant %s", in, got, want)
		}
		if again, _ := cleaned(got); again != got {
			t.Errorf("%s\nreads otherwise again: %s\n%s", in, got, again)
		}
	}
}

// A heading that named something keeps no id, made from that name, and
// isn't in the contents; any other is, with its own label, one whose id is
// Zonewiki's own too (elementids.go).
func TestStrangersHeadings(t *testing.T) {
	got, toc := cleaned(`<h2 id="a">A <a href="/ok">b</a> <code>c</code></h2><h2 id="x-acme-y">acme</h2><h3 id="on-acme" class="k">On ` + AnotherPage +
		`</h3><h2 id="acme-png"><img src="/no" alt="acme.png"></h2><h1 id="t">T</h1><h2 id="user-content-z">Z</h2>`)
	want := `<h2 id="a">A <a href="/ok">b</a> <code>c</code></h2><h2>(another page)</h2><h3 class="k">On ` + AnotherPage +
		`</h3><h2>(an image)</h2><h1 id="t">T</h1><h2 id="user-content-z">Z</h2>`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if len(toc) != 2 || toc[0] != (TOCEntry{2, "a", "A b <code>c</code>"}) || toc[1].ID != "user-content-z" {
		t.Errorf("contents: %+v", toc)
	}
}
