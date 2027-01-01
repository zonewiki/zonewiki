package render

import (
	"fmt"
	"strings"
	"testing"

	"zonewiki/internal/mdtext"
)

// cleaned: html for strangers who may open and load what starts with
// "/ok", follow a "#part", and read any words but "acme".
func cleaned(html string) (string, []TOCEntry) {
	ok := func(target string) (string, bool) { return target, strings.HasPrefix(target, "/ok") }
	link := func(target string) (string, bool) {
		return target, strings.HasPrefix(target, "/ok") || strings.HasPrefix(target, "#")
	}
	words := func(s string) string { return strings.ReplaceAll(s, "acme", mdtext.AnotherPage) }
	return Strangers{Link: link, Load: ok, Words: words, Drawn: words}.Clean(html)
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
		`<img src=/ok srcset="/ok/1 1x, /ok/2 2x">`:                                   `<img src="/ok" srcset="/ok/1 1x, /ok/2 2x" loading="lazy">`,
		`<img src=/ok srcset="/ok/1 1x, /no 2x">`:                                     `<img src="/ok" loading="lazy">`,
		`<video src=/ok poster=/no controls></video>`:                                 `<video src="/ok" controls=""></video>`,
		`<iframe src=/ok title=t sandbox="allow-scripts">a</iframe>`:                  `<iframe src="/ok" title="t" sandbox="" referrerpolicy="no-referrer"></iframe>a`,
		`<iframe src=/ok title="on acme"></iframe>`:                                   `<iframe src="/ok" title="on (another page)" sandbox="" referrerpolicy="no-referrer"></iframe>`,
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
		"<pre><code class=\"language-mermaid\">%%{init: {}}%%\n%% secret\nA[[b]] --&gt; acme\nclick A \"../secret\"\n  link A: b @ ../secret\nlink A \"../secret\" \"tip\"\nlink --&gt; B\n</code></pre>": "<pre><code class=\"language-mermaid\">%%{init: {}}%%\n\nA[[b]] --&gt; " + x + "\n\n\n\nlink --&gt; B\n</code></pre>",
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
		`<style>a{content:'url("#'; b:url(//t.example/x);q:'")'}</style>`:                        `<style>a{content:'none'}</style>`,
		`<style>a{content:'url("#'} @import '//t.example/x';b{q:'")'}</style>`:                   `<style>a{content:'none'}</style>`,
		`<style>a{content:"url('#"; b:url(//t.example/x);q:"')"}</style>`:                        `<style>a{content:"none"}</style>`,
		`<style>a{content:'url("/ok#'; b:url(//t.example/x);q:'")'}</style>`:                     `<style>a{content:'none'}</style>`,
		`<p style="content:'url(&quot;#'; b:url(//t.example/x);q:'&quot;)'">a</p>`:               `<p style="content:&#39;none&#39;">a</p>`,
		`<style>b{fill:url('#paint0_linear_1:2') url(#Ü-1.b) url(#)}</style>`:                    `<style>b{fill:url("#paint0_linear_1:2") url("#Ü-1.b") none}</style>`,
		`<style>p{b:url(/no}</style>a`:                                                           `a`,
		`<style>p::after{content:"acme"}</style>a`:                                               `a`,
		`<style>p{}</styles><b></STYLE >a`:                                                       `a`,
		`a<style>p{}`:                                                                            `a`,
		"<svg>\n<style>&#64;import '//no';</style></svg>a":                                       "<svg>\n</svg>a",
		`<svg><style>p{b:ur&#108;(//no)}</style></svg>a`:                                         `<svg></svg>a`,
		`<svg><style/><g/></svg>a`:                                                               `<svg><g /></svg>a`,
		// Targets the render left as text.
		`<p>[a](../b.md) c [d](e "f :) g") h</p>`:                  `<p>[a] c [d] h</p>`,
		`[a](&lt;../b (x).md&gt; 't') c ![d](e(f)g) h`:             `[a] c [an image] h`,
		`![b \[1\] [c].png](b.png) [![b.png](b.png) d](e) [f](g`:   `[an image] [[an image] d] [f]`,
		`<p title="[a](../b.md 'c') d">e</p>`:                      `<p title="[a] d">e</p>`,
		"[a]:\n  ../b.md\n'c'\n\n[d]: ../e.md\n  \"f\"\n[g]:\n\nh": "[a]:\n\n[d]:\n[g]:\n\nh",
		// A link's words that are only the name of what it would open.
		`<a href="../B%20c.md">b C</a> <a href="../b.md#c">b.md</a> <a href="/no/b.pdf?c" title="t">b.pdf</a>`:     AnotherPage + ` ` + AnotherPage + ` ` + AnotherPage,
		`<a href="b.md"><code>b</code>.<em>md</em></a> c`:                                                          AnotherPage + ` c`,
		`<a href="b.md"><div>b</div><!-- c --></a>d`:                                                               AnotherPage + `d`,
		`<p><a href="b.md">b</p>c<a href="b.md">b<a href="/ok">d</a>`:                                              `<p>` + AnotherPage + `</p>c` + AnotherPage + `<a href="/ok">d</a>`,
		`<a href="b.md" aria-label="b">c</a> <a href="b.md">the b</a> <a href="/ok/b.md">b.md</a>`:                 `<a>c</a> <a>the b</a> <a href="/ok/b.md">b.md</a>`,
		`<a href="` + "unopened:../_assets/b%20c.pdf?d" + `">b c.pdf</a> <a href="` + "unopened:b.pdf" + `">c</a>`: AnotherPage + ` <a>c</a>`,
		`[b \[1\].pdf](../b%20[1].pdf) [B](&lt;../b.md&gt; "t") [c](b.md) [b](/ok/b) [b](b`:                        `[` + x + `] [` + x + `] [c] [b] [` + x + `]`,
		`[b c.pdf](<../b c.pdf>) [b c.md](<b c.md>) [d](<b c.md>)`:                                                 `[` + x + `] [` + x + `]<b> [d]<b>`,
		`<a href="b">b<1</a> <a href="b">b</a>`:                                                                    `<a>b&lt;1</a> ` + AnotherPage,
		"[b.pdf]: ../b.pdf 't'\n[b.pdf]: /ok/b.pdf":                                                                "[" + x + "]:\n[b.pdf]:",
		`[a](../b <em>c</em> <code>d</code>.md) e`:                                                                 `[a]<em></em><code></code> e`,
		`<p>[a](../b</p>c`: `<p>[a]</p>c`,
		"[a](../b\n\nc":    "[a]\n\nc",
		"[a]: ../b.md 'c'\n[d]: e\n[f]: &lt;g h&gt;\n[i]: j/k l": "[a]:\n[d]: e\n[f]:\n[i]: j/k l",
		`<code>[a](b)</code> f(x)[1] (y)`:                        `<code>[a](b)</code> f(x)[1] (y)`,
		`[a](&lt;../b).md&gt; 't') c`:                            `[a] c`,
		// A wikilink left as text, with tags in it.
		`a [[b/<em>c</em> <code>d</code> [e]]] f`: `a ` + x + `<em></em><code></code> f`,
		`<a href="/no">x [[b</a>|c]] d`:           `<a>x ` + x + `</a> d`,
		`<p>[[a</p>b]] [[<b>c</b>`:                `<p>[[a</p>b]] [[<b>c</b>`,
		// Links to a part that isn't there, a wikilink's words with them.
		`<a href="#a">x</a><a href="#b" title="t">y</a><p id="a"></p>`:                         `<a href="#a">x</a><a>y</a><p id="a"></p>`,
		`<a href="#b" class="wikilink">b <em>c</em></a>d <a class="wikilink" href="#">e</a>`:   AnotherPage + `d <a class="wikilink" href="#">e</a>`,
		`<a href="#m%C3%BC">x</a><a href="#n">y</a><p id="mü"></p><p id="user-content-n"></p>`: `<a href="#m%C3%BC">x</a><a href="#n">y</a><p id="mü"></p><p id="user-content-n"></p>`,
		`<a href="#b" class="wikilink">b<p>c</p>`:                                              AnotherPage + `<p>c</p>`,
		`<path fill="url(/no#a)" stroke="url(#b)"/>`:                                           `<path fill="none" stroke="url(&#34;#b&#34;)" />`,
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

// An address that opens nothing does so whoever is asked for it.
func TestStrangersUnopenedTarget(t *testing.T) {
	all := func(target string) (string, bool) { return target, true }
	words := func(s string) string { return s }
	in := `<a href="` + UnopenedTarget("b.md") + `">c</a><img src="` + UnopenedTarget("b.png") + `">`
	if got, _ := (Strangers{Link: all, Load: all, Words: words, Drawn: words}).Clean(in); got != "<a>c</a>"+anImage {
		t.Errorf("%s", got)
	}
	// Links in links left as text are asked for a name's length, not each
	// for all that is in it.
	var target openTarget
	target.cut(strings.Repeat("[", 3000)+strings.Repeat("](a)", 3000), nil, func(words, _ string) bool {
		if len(words) > maxTargetRead {
			t.Fatalf("asked for words of %d bytes", len(words))
		}
		return false
	})
}

// A heading that named something keeps no id, made from that name, and
// isn't in the contents; any other is, with its own label, one whose id is
// Zonewiki's own too (elementids.go).
func TestStrangersHeadings(t *testing.T) {
	got, toc := cleaned(`<h2 id="a-b-c-1">A <a href="/ok">b</a> <code>c</code></h2><h2 id="x-acme-y">acme</h2><h3 id="on-acme" class="k">On ` + AnotherPage +
		`</h3><h2 id="acme-png"><img src="/no" alt="acme.png"></h2><h1 id="t">T</h1><h2 id="user-content-z">Z</h2>`)
	want := `<h2 id="a-b-c-1">A <a href="/ok">b</a> <code>c</code></h2><h2>(another page)</h2><h3 class="k">On ` + AnotherPage +
		`</h3><h2>(an image)</h2><h1 id="t">T</h1><h2 id="user-content-z">Z</h2>`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if len(toc) != 2 || toc[0] != (TOCEntry{2, "a-b-c-1", "A b <code>c</code>"}) || toc[1].ID != "user-content-z" {
		t.Errorf("contents: %+v", toc)
	}
	// Its id is made of its text but a footnote's number and a picture that
	// is a link; and one that says a name a link in it said goes, and with
	// it what led there.
	got, _ = cleaned(`<h2 id="costs">Costs<sup id="fnref:1"><a href="#fn:1" class="footnote-ref">1</a></sup> <a href="/ok" class="external-image">p</a></h2>` +
		`<h2 id="on-secret">On <a href="#secret" class="wikilink">secret</a></h2><a href="#on-secret">x</a><a href="#costs">y</a><p id="fn:1"></p>`)
	want = `<h2 id="costs">Costs<sup id="fnref:1"><a href="#fn:1" class="footnote-ref">1</a></sup> <a href="/ok" class="external-image">p</a></h2>` +
		`<h2>On ` + AnotherPage + `</h2><a>x</a><a href="#costs">y</a><p id="fn:1"></p>`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// A long chain of such headings ends.
	var chain strings.Builder
	for i := range 40 {
		fmt.Fprintf(&chain, `<h2 id="to-s%d">to <a href="#to-s%d" class="wikilink">s%d</a></h2>`, i, i+1, i)
	}
	asked := 0
	same := func(s string) string { return s }
	got, _ = Strangers{Link: func(target string) (string, bool) { asked++; return target, true }, Words: same, Drawn: same}.Clean(chain.String())
	if strings.Contains(got, `class="wikilink"`) || asked > 40*(maxPartRounds+1) {
		t.Errorf("a chain of links to parts that aren't there: %d links asked for, %.300s", asked, got)
	}
}
