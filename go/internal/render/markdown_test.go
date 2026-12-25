package render

import (
	"fmt"
	gohtml "html"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
	"zonewiki/internal/mdtext"
)

func expectIn(t *testing.T, html string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(html, w) {
			t.Errorf("missing %q in\n%s", w, html)
		}
	}
}

func expectNot(t *testing.T, html string, unwanted ...string) {
	t.Helper()
	for _, u := range unwanted {
		if strings.Contains(html, u) {
			t.Errorf("unexpected %q in\n%s", u, html)
		}
	}
}

func render(t *testing.T, src string, env Env) string {
	t.Helper()
	return Markdown(src, &env, false)
}

// noProblem: the log taskItems and the functions that use it are handed,
// which fails the test: no box the parser finds is without its mark.
func noProblem(t *testing.T) func(format string, args ...any) {
	return func(format string, args ...any) {
		t.Helper()
		t.Errorf("logged: "+format, args...)
	}
}

// at: when a tick in a test is done.
var at = time.Date(2026, 6, 13, 9, 0, 0, 0, time.UTC)

// The lines mdtext._TASK_ITEM_RE counts get a checkbox, no others: the
// Nth checkbox ticks the Nth of them.
func TestCheckboxes(t *testing.T) {
	html := render(t, "- [ ] open\n- [x] done\n- [X] Done\n- [ ]\n- [ ]x\n- plain\n\n1. [ ] numbered\n\n- [ ] loose\n\n- [x]\ttab\n", Env{})
	if n := strings.Count(html, `class="task-list-item-checkbox"`); n != 6 { // as mdtext._task_item_lines counts
		t.Errorf("%d checkboxes, want 6:\n%s", n, html)
	}
	expectIn(t, html,
		`<li class="task-list-item"><input class="task-list-item-checkbox" type="checkbox" /> open</li>`,
		`<input class="task-list-item-checkbox" type="checkbox" checked="checked" /> done`,
		`<li>[ ]</li>`, `<li>[ ]x</li>`, `<li>plain</li>`,
		`<p><input class="task-list-item-checkbox" type="checkbox" /> loose</p>`)
	expectNot(t, html, "disabled")
}

// With LineBreaks (a task's comment) a line's end in a paragraph is a line
// break; without, lines in a row join. Code keeps its lines either way.
func TestLineBreaks(t *testing.T) {
	src := "one\ntwo *three*\n\n- a\n  b\n\n```\nx\ny\n```\n"
	html := render(t, src, Env{LineBreaks: true})
	expectIn(t, html, "<p>one<br />\ntwo <em>three</em></p>", "<li>a<br />\nb</li>", "<code>x\ny\n</code>")
	if n := strings.Count(html, "<br />"); n != 2 {
		t.Errorf("%d line breaks, want 2:\n%s", n, html)
	}
	expectNot(t, render(t, src, Env{}), "<br />")
}

func TestAlerts(t *testing.T) {
	html := render(t, "> [!NOTE]\n> Body *here*.\n\n> [!warning]\n> Lower case.\n\n> [!TIP] not alone\n\n> [!NOPE]\n> x\n\n---\n\n> just a quote\n", Env{})
	expectIn(t, html,
		"<div class=\"markdown-alert markdown-alert-note\">\n<p class=\"markdown-alert-title\">Note</p>\n<p>Body <em>here</em>.</p>\n</div>",
		`<div class="markdown-alert markdown-alert-warning">`, `<p class="markdown-alert-title">Warning</p>`,
		"<blockquote>\n<p>[!TIP] not alone</p>", "<p>[!NOPE]\nx</p>",
		"<blockquote>\n<p>just a quote</p>")
}

// Heading ids are what mdtext.section_anchor computes for [[Page#Section]]:
// h1–h3 only, unique with -1, -2 …
func TestHeadingIDs(t *testing.T) {
	html := render(t, "# Über *alles*\n## Hello `code` & more ![x](i.png)\n## Hello `code` & more\n#### Deep\n", Env{})
	expectIn(t, html, `<h1 id="über-alles">`, `<h2 id="hello-code--more">`, `<h2 id="hello-code--more-1">`, "<h4>Deep</h4>")
}

// A heading's quotes and dashes, curled by the typographer, leave its id as
// a #Section link has it: "it's" is its, not itrsquos.
func TestHeadingIDsOfTypography(t *testing.T) {
	for _, heading := range []string{"An assistant's changes", `"Quoted" and 'single'`} {
		html := render(t, "## "+heading+"\n", Env{})
		expectIn(t, html, `<h2 id="`+mdtext.SectionAnchor(heading)+`">`)
	}
}

func TestSections(t *testing.T) {
	src := "# Title\n## One\n### Two\n#### Not one\n## Three\n"
	html := render(t, src, Env{EditSlug: "notes/my page", SectionChips: map[string]string{"two": "<details>☑ 1</details>"}})
	expectIn(t, html,
		`<div class="section-header section-header-h2"><h2 id="one">One</h2><a href="/edit/notes/my%20page?section=1" class="section-edit-btn" aria-label="Edit section" title="Edit section"></a></div>`,
		`<h3 id="two">Two</h3><details>☑ 1</details><a href="/edit/notes/my%20page?section=2"`,
		`?section=3"`, "<h1 id=\"title\">Title</h1>\n", "<h4>Not one</h4>")
	// Without edit_slug (a preview): no ✎, the chips still.
	html = render(t, src, Env{SectionChips: map[string]string{"two": "<details>☑ 1</details>"}})
	expectIn(t, html, "<h3 id=\"two\">Two</h3><details>☑ 1</details>\n")
	expectNot(t, html, "section-header", "section-edit-btn")
}

func TestImages(t *testing.T) {
	html := render(t, "![alt|300](x.png)\n\nText ![i|20](y.png) more\n\n[![a](b.png)](c)\n", Env{})
	expectIn(t, html,
		`<p class="img-block"><img src="x.png" alt="alt" style="max-width:100%;width:300px" /></p>`,
		`<p>Text <img src="y.png" alt="i" style="max-width:100%;width:20px" /> more</p>`,
		`<p><a href="c"><img src="b.png" alt="a" /></a></p>`)
	// In a table cell the width's | is written \| (a cell's pipe).
	expectIn(t, render(t, "| a |\n|---|\n| ![i\\|20](y.png) |\n", Env{}),
		`<td><img src="y.png" alt="i" style="max-width:100%;width:20px" /></td>`)
}

func TestExternalLinks(t *testing.T) {
	html := render(t, "[a](https://example.com) [b](/page/x) [c](http://leaf.local:5000/page/y) www.example.org http://nas:5000/x <https://auto.link> me@example.com or https://example.com/a?b=1.\n",
		Env{Host: "leaf.local:5000"})
	expectIn(t, html,
		`<a href="https://example.com" target="_blank" rel="noopener noreferrer">a</a>`,
		`<a href="/page/x">b</a>`, `<a href="http://leaf.local:5000/page/y">c</a>`,
		`<a href="http://www.example.org" target="_blank" rel="noopener noreferrer">www.example.org</a>`,
		`<a href="http://nas:5000/x" target="_blank" rel="noopener noreferrer">http://nas:5000/x</a>`,
		`<a href="https://auto.link" target="_blank" rel="noopener noreferrer">https://auto.link</a>`,
		`<a href="mailto:me@example.com">me@example.com</a>`,
		`<a href="https://example.com/a?b=1" target="_blank" rel="noopener noreferrer">https://example.com/a?b=1</a>.`) // the sentence's dot stays out
}

func TestTaskDates(t *testing.T) {
	html := render(t, "- [x] done <!--t:2026-06-12T18:35:00 d:2026-06-13T09:00:00-->\n- [x] old <!--d:2026-06-13T09:00:00-->\n\n`<!--d:2026-06-13T09:00:00-->`\n", Env{})
	expectIn(t, html,
		`<span class="task-date task-date-created" title="Created 2026-06-12T18:35:00">2026-06-12</span><span class="task-date task-date-done" title="Done 2026-06-13T09:00:00">2026-06-13</span>`,
		`old <span class="task-date task-date-done" title="Done 2026-06-13T09:00:00">2026-06-13</span>`,
		`<code>&lt;!--d:2026-06-13T09:00:00--&gt;</code>`)
}

// A done chip names who ticked the box, unless that is the reader.
func TestTaskDatesNameWhoTicked(t *testing.T) {
	src := "- [x] a <!--d:2026-06-13T09:00:00 by:anna-->\n- [x] b <!--t:2026-06-12T18:35:00 d:2026-06-13T09:00:00 by:anna-->\n"
	other := `<span class="task-date task-date-done" title="Done 2026-06-13T09:00:00 by anna">2026-06-13 · <span class="task-date-by">anna</span></span>`
	html := render(t, src, Env{Reader: "bob"})
	if strings.Count(html, other) != 2 {
		t.Errorf("for bob: %s", html)
	}
	if html := render(t, src, Env{}); strings.Count(html, other) != 2 {
		t.Errorf("for no one signed in: %s", html)
	}
	html = render(t, src, Env{Reader: "anna"})
	if strings.Contains(html, "anna") || strings.Count(html, `<span class="task-date task-date-done" title="Done 2026-06-13T09:00:00">2026-06-13</span>`) != 2 {
		t.Errorf("for anna, who ticked them: %s", html)
	}
	expectIn(t, render(t, "- [x] c <!--d:2026-06-13T09:00:00 by:Anna-->\n", Env{}), "<!--d:2026-06-13T09:00:00 by:Anna-->")
}

// The rest is goldmark's: tables, strikethrough, footnotes, deflists, raw HTML.
func TestGoldmarkFeatures(t *testing.T) {
	html := render(t, "| a | b |\n|---|:-:|\n| 1 | ~~2~~ |\n\nA note[^1].\n\n[^1]: The note.\n\nTerm\n: Def\n\n<div class=\"x\">raw</div>\n", Env{})
	expectIn(t, html, "<table>", "<del>2</del>", `class="footnote-ref"`, "The note.", "<dt>Term</dt>", `<div class="x">raw</div>`)
}

// markdown-it's smartquotes and replacements: curly quotes and dashes, not « ».
func TestTypographer(t *testing.T) {
	html := render(t, "\"Quoted\" it's -- a --- b... <<x>>\n", Env{})
	expectIn(t, html, "&ldquo;Quoted&rdquo;", "it&rsquo;s", "&ndash;", "&mdash;", "&hellip;", "&lt;&lt;x&gt;&gt;")
}

// Links markdown-it refuses are their text: javascript:, vbscript:, data:
// but an image's.
func TestUnsafeLinks(t *testing.T) {
	html := render(t, "[a](javascript:alert(1)) [b](VBScript:x) [c](data:text/html,x) [d](data:image/png;base64,AA) [e](file:///x)\n", Env{})
	expectIn(t, html, "<p>a b c ", `<a href="data:image/png;base64,AA"`, `<a href="file:///x"`)
	expectNot(t, html, "javascript", "VBScript", "text/html")
}

// An autolink to such a URL is its text too.
func TestUnsafeAutolinks(t *testing.T) {
	html := render(t, "<javascript:alert(1)> <VBScript:x> <data:text/html,x> <https://x.org/a>\n", Env{})
	expectIn(t, html, "<p>javascript:alert(1) VBScript:x data:text/html,x ", `<a href="https://x.org/a"`)
	expectNot(t, html, `href="javascript`, `href="VBScript`, `href="data`)
}

// Comments and sources render inline: no block syntax.
func TestInline(t *testing.T) {
	if got := Markdown("# not a heading *but em*", &Env{}, true); got != "# not a heading <em>but em</em>" {
		t.Errorf("got %q", got)
	}
	if got := Markdown("- not a list", &Env{}, true); got != "- not a list" {
		t.Errorf("got %q", got)
	}
}

// A page's raw HTML can't make or submit a form, nor refresh or re-base
// the page, nor make a <script> (data Zonewiki's own scripts might read): those
// tags show as text; the rest stays as written, and Zonewiki's own checkboxes
// are inputs still.
func TestRawHTMLDefused(t *testing.T) {
	html := render(t, "<form method=\"post\" action=\"/delete/x\">\n<button>Go</button>\n</form>\n\n"+
		"Inline <button formaction=\"/delete/y\" form=\"page-menu\">click</button> and <INPUT type=submit>.\n\n"+
		"<meta http-equiv=\"refresh\" content=\"0; url=https://evil.example\">\n\n"+
		"<script type=\"application/json\" class=\"tasks-initial\">{}</script>\n\n"+
		"Inline <SCRIPT>x</SCRIPT>.\n\n"+
		"<div class=\"note\">kept <b>bold</b> <formula>x</formula></div>\n\n- [ ] mine\n", Env{})
	expectNot(t, html, "<form ", "<button", "<INPUT", "<meta", "</form>", "</button>", "<script", "<SCRIPT")
	expectIn(t, html, "&lt;form method", "&lt;button>Go&lt;/button>", "&lt;/form>", "&lt;button formaction",
		"&lt;INPUT type=submit>", "&lt;meta http-equiv", `&lt;script type="application/json" class="tasks-initial">{}&lt;/script>`,
		"&lt;SCRIPT>x&lt;/SCRIPT>", `<div class="note">kept <b>bold</b> <formula>x</formula></div>`,
		`<input class="task-list-item-checkbox" type="checkbox" />`)
	if notes := Markdown("a <form action=/x><button>b</button></form>", &Env{}, true); strings.Contains(notes, "<form ") {
		t.Errorf("a task's notes (inline): %s", notes)
	}
	// An iframe's srcdoc is a document of the page's origin, its form
	// written as entities: renamed, in every way of writing the attribute.
	for _, src := range []string{
		`<iframe srcdoc="&lt;form method=post action=/delete/x&gt;&lt;button&gt;Go&lt;/button&gt;&lt;/form&gt;"></iframe>`,
		`<iframe title=">" SRCDOC='&lt;form&gt;'></iframe>`,
		`<iframe/srcdoc="&lt;form&gt;"></iframe>`,
		"<div>\n<iframe\nsrcdoc=\"&lt;form&gt;\"></iframe>\n</div>\n",
		`text <iframe srcdoc="&lt;form&gt;"></iframe> inline`,
		// A quote in an unquoted value is the value's, not a string's start.
		`<iframe a=b' srcdoc="&lt;form method=post action=/delete/x&gt;&lt;button&gt;Go&lt;/button&gt;&lt;/form&gt;"></iframe>`,
		`<iframe a=b" srcdoc='&lt;form&gt;'></iframe>`,
		"<iframe a='x' b=c' srcdoc\t =\n\"&lt;form&gt;\"></iframe>",
		// Out of a comment a pattern would take for a quoted value.
		`<!-- <a title=" --><iframe srcdoc="&lt;form&gt;"></iframe><!-- " -->`,
		// The name ends the raw HTML, the "=" is the text after it.
		"- <pre></pre><iframe srcdoc\n  =&lt;form/action=/delete/x&gt;&lt;button&gt;Go&lt;/button&gt;\n",
	} {
		got := Markdown(src, &Env{}, false)
		// No srcdoc left but the renamed one, unless goldmark shows the
		// whole tag as text.
		asText := !strings.Contains(got, "<iframe") && strings.Contains(got, "&lt;iframe")
		if !asText && (regexp.MustCompile(`(?i)(^|[^-])srcdoc`).MatchString(got) || !strings.Contains(got, "data-defused-srcdoc")) {
			t.Errorf("%s:\n%s", src, got)
		}
	}
	// The word in text stays.
	if got := Markdown("<div>\nthe srcdoc attribute\n</div>\n", &Env{}, false); !strings.Contains(got, "the srcdoc attribute") {
		t.Errorf("text: %s", got)
	}
	// A link's ping posts to its URLs when the link is followed: renamed,
	// however it is written; a longer name ending in "ping" stays.
	for _, src := range []string{
		`<a href="/page/index" ping="/delete/x">go</a>`,
		"<div>\n<a href=/x PING = '/delete/x'>go</a>\n</div>\n",
		`text <a/ping=/delete/x href=/x>go</a> inline`,
		`<a href="/x"ping="/delete/x">go</a>`,
		"<a href=/x\nping\n=/delete/x>go</a>",
	} {
		got := Markdown(src, &Env{}, false)
		asText := !strings.Contains(got, "<a ") && strings.Contains(got, "&lt;a")
		if !asText && (regexp.MustCompile(`(?i)(^|[^-])ping\s*=`).MatchString(got) || !strings.Contains(strings.ToLower(got), "data-defused-ping")) {
			t.Errorf("%s:\n%s", src, got)
		}
	}
	if got := Markdown(`<span data-mapping="a" data-ping="b">shipping = free</span>`, &Env{}, false); !strings.Contains(got, `data-mapping="a" data-ping="b">shipping = free`) {
		t.Errorf("other names: %s", got)
	}
}

// A lazy frame loads or not by what the page's style makes of the reader's
// view, which an HTML file in it can tell another host (WebKit's
// preconnect): no element says loading.
func TestRawHTMLLoadsNothingLazily(t *testing.T) {
	live := regexp.MustCompile(`(?i)(^|[^-])loading`)
	for _, src := range []string{
		`<iframe loading="lazy" src="/uploads/main/r.html"></iframe>`,
		"<div>\n<iframe src=/x LOADING = lazy></iframe>\n</div>\n",
		"<div>\n<iframe/loading=lazy src=/x></iframe>\n</div>\n",
		"<div>\n<iframe src=\"/x\"loading='lazy'></iframe>\n</div>\n",
		"<div>\n<iframe a=b' loading=\"lazy\" src=/x></iframe>\n</div>\n",
		"<iframe src=/x\nloading\n=lazy>",
		"- <pre></pre><iframe loading\n  =lazy src=/x>\n",
	} {
		for _, inline := range []bool{false, true} {
			got := Markdown(src, &Env{}, inline)
			if !strings.Contains(got, "&lt;iframe") && (live.MatchString(got) || !strings.Contains(strings.ToLower(got), "data-defused-loading")) {
				t.Errorf("%s (inline %v):\n%s", src, inline, got)
			}
		}
	}
	for _, src := range []string{`<a href="/search?loading=1">the loading bay</a>`, "<div>\nloading <b>x</b>\n</div>\n"} {
		if got := Markdown(src, &Env{}, false); strings.Contains(got, "defused") {
			t.Errorf("%s:\n%s", src, got)
		}
	}
}

// A tag that raw HTML leaves open ends with it: the text after it (a tight
// list's has no tag before it) is never read as the tag's attributes,
// whatever quote the tag is open in. Raw HTML whose tags are plainly whole
// gets nothing after it.
func TestRawHTMLsTagsEndWithIt(t *testing.T) {
	for _, open := range []string{
		`<iframe`, `<iframe `, `<iframe width=600`, `<iframe title=`, `<iframe title="x`, `<iframe title='x`,
		`<iframe title="a>b`, `<iframe a="b"`, `<iframe a=b' c="d>`, `<iframe ="x c="d>`, `<iframe a='<b>`, `</div `, `<!x`, `<`,
		`<!-- <a title=" --><iframe title=">`,
	} {
		for _, src := range []string{"- <pre></pre>" + open + "\n  srcdoc=x loading=lazy\n- b\n", "- a\n  - <pre></pre>" + open + "\n    srcdoc=x\n"} {
			got := Markdown(src, &Env{}, false)
			if end := strings.Index(got, tagEnd); end < 0 || end > strings.Index(got, "srcdoc=x") {
				t.Errorf("%s:\n%s", src, got)
			}
		}
	}
	// A processing instruction ends for the browser at its first ">".
	if got := Markdown("a <? > <iframe title=\"?> srcdoc=x\n", &Env{}, false); !strings.Contains(got, tagEnd+" srcdoc=x") {
		t.Errorf("inline:\n%s", got)
	}
	for _, src := range []string{
		"<div class=\"note\" hidden>\nkept <b id='x'>bold</b><br/>\n</div>\n", "<details open>\n<summary>More</summary>\n\ntext\n\n</details>\n",
		"<!-- a comment -->\n", "<img src=/x width = 100>\n", "<style>\na > b { color: red }\n</style>\n", "a <kbd>x</kbd> <!-- y --> b\n",
	} {
		if got := Markdown(src, &Env{}, false); strings.Contains(got, tagEnd) {
			t.Errorf("%s:\n%s", src, got)
		}
	}
}

// An element's attributionsrc has a browser with attribution reporting ask
// its URLs as the page shows, with the viewer's cookie and no click:
// renamed on every element, however it is written, with a value or none
// (the element's own src is asked then), and each time it stands there
// (the browser takes the first). A longer name ending in it stays.
func TestRawHTMLHasNoAttributionsrc(t *testing.T) {
	live := regexp.MustCompile(`(?i)(^|[^-])attributionsrc`)
	for _, src := range []string{
		`<img src="/uploads/main/a.png" attributionsrc="/groups/dev">`,
		"<div>\n<img src=/x AttributionSrc = '/groups/dev'>\n</div>\n",
		"<div>\n<a/attributionsrc=/groups/dev href=/x>go</a>\n</div>\n",
		"<div>\n<a href=\"/x\"attributionsrc=\"/groups/dev\">go</a>\n</div>\n",
		"<img src=/x\nattributionsrc\n=/groups/dev>",
		`<img attributionsrc src="/groups/dev">`,
		`<img src="/groups/dev" attributionsrc>`,
		`<img src="/groups/dev" attributionsrc/>`,
		`<img attributionsrc attributionsrc="/groups/dev" src=/x>`,
		`<video attributionsrc="/groups/dev"></video>`,
		"<div>\n<img a=b' attributionsrc=\"/groups/dev\" src=/x>\n</div>\n",
		"- <pre></pre><img attributionsrc\n  =/groups/dev>\n",
	} {
		for _, inline := range []bool{false, true} {
			got := Markdown(src, &Env{}, inline)
			// goldmark shows what it takes for no tag as text.
			asText := regexp.MustCompile(`&lt;(img|a|video)`).MatchString(got) && !regexp.MustCompile(`<(img|a|video)[\s/]`).MatchString(got)
			if !asText && (live.MatchString(got) || !strings.Contains(strings.ToLower(got), "data-defused-attributionsrc")) {
				t.Errorf("%s (inline %v):\n%s", src, inline, got)
			}
		}
	}
	if got := Markdown(`<span data-attributionsrc="a">b</span>`, &Env{}, false); !strings.Contains(got, `<span data-attributionsrc="a">b`) {
		t.Errorf("another name: %s", got)
	}
}

// A page's raw HTML gives no element one of Zonewiki's ids or names (its
// scripts find elements by id, the browser by name: window.x): theirs get
// "user-content-" in front, however written, and a label's for and an
// SVG's url(#…) follow;
// a longer name ending in "id", a URL's "?id=" and Zonewiki's own ids stay.
func TestRawHTMLIDsAreItsOwn(t *testing.T) {
	for src, want := range map[string]string{
		`<data id="task-edit-id" value="x">a</data>`:                                         `<data id="user-content-task-edit-id" value="x">a</data>`,
		"<div>\n<a ID = 'tasks-app' NAME=note>a</a>\n</div>\n":                               `<a ID = 'user-content-tasks-app' NAME=user-content-note>a</a>`,
		"<div>\n<img/id=katex src=/x.png>\n</div>\n":                                         `<img/id=user-content-katex src=/x.png>`,
		"<div>\n<a href=\"/x\"name=\"hljs\">a</a>\n</div>\n":                                 `<a href="/x"name="user-content-hljs">a</a>`,
		"<a href=/x\nid\n=\"y\">a</a>":                                                       "<a href=/x\nid\n=\"user-content-y\">a</a>",
		`<svg><linearGradient id="g"/><rect fill="url(#g)" style="fill: url( '#g')"/></svg>`: `<svg><linearGradient id="user-content-g"/><rect fill="url(#user-content-g)" style="fill: url( '#user-content-g')"/></svg>`,
		`<label FOR = "task-add-btn">add</label>`:                                            `<label FOR = "user-content-task-add-btn">add</label>`,
		`<span data-id="a" grid="b"><a href="/page/x?id=5&amp;name=n">a</a></span>`:          `<span data-id="a" grid="b"><a href="/page/x?id=5&amp;name=n">a</a></span>`,
		"<div>\n\n## Zone's heading\n\n</div>\n":                                             `<h2 id="zones-heading">`,
	} {
		if got := Markdown(src, &Env{HeadingIDs: HeadingAsID}, false); !strings.Contains(got, want) {
			t.Errorf("%s:\n%s", src, got)
		}
	}
	// The name ends the raw HTML, the "=" is the text after it.
	if got := Markdown("- <pre></pre><a id\n  =x>a</a>\n", &Env{}, false); regexp.MustCompile(`<a id\s*=`).MatchString(got) {
		t.Errorf("at the end: %s", got)
	}
}

// What in a page's SVG names one of its elements finds it with its
// "user-content-" (TestRawHTMLIDsAreItsOwn), and so never one of Zonewiki's:
// a <use>'s href and xlink:href, a gradient's template, an animation's
// target, url(#…) in the attributes and styles that take one, a "#" written
// as a character reference too. A link's href to #note too, of any
// element (hashTarget finds the heading from it); a URL with more than a
// fragment stays, as does a data-href.
func TestSVGReferencesFindThePagesOwn(t *testing.T) {
	for src, want := range map[string]string{
		`<svg><symbol id="dot"/><use href="#dot"/><use xlink:href='#dot' x="1"/><USE HREF=#dot /></svg>`: `<svg><symbol id="user-content-dot"/><use href="#user-content-dot"/><use xlink:href='#user-content-dot' x="1"/><USE HREF=#user-content-dot /></svg>`,
		"<svg><use\nhref = \" #dot\"/></svg>":                                                                                        "<svg><use\nhref = \" #user-content-dot\"/></svg>",
		`<svg><use href="&#35;dot"/><use href="&#x23;dot"/><use href="&num;dot"/></svg>`:                                             `<svg><use href="#user-content-dot"/><use href="#user-content-dot"/><use href="#user-content-dot"/></svg>`,
		`<svg><linearGradient id="b" href="#a"/><textPath href="#p">t</textPath><set href="#modal" attributeName="x" to="1"/></svg>`: `<svg><linearGradient id="user-content-b" href="#user-content-a"/><textPath href="#user-content-p">t</textPath>&lt;set href="#user-content-modal" attributeName="x" to="1"/></svg>`,
		`<svg><path marker-end="url(#m)" clip-path="url('#c')" mask="url(&#35;k)" filter="URL( #f)"/></svg>`:                         `<svg><path marker-end="url(#user-content-m)" clip-path="url('#user-content-c')" mask="url(#user-content-k)" filter="URL( #user-content-f)"/></svg>`,
		`<svg><a href="#note"><text>x</text></a><use href="/x.svg#dot"/></svg> <a href="#note">n</a>`:                                `<svg><a href="#user-content-note"><text>x</text></a><use href="/x.svg#user-content-dot"/></svg> <a href="#user-content-note">n</a>`,
		`<svg><use data-href="#dot"/></svg>`:                                                                                         `<svg><use data-href="#dot"/></svg>`,
	} {
		if got := Markdown(src, &Env{}, false); !strings.Contains(got, want) {
			t.Errorf("%s:\n%s", src, got)
		}
	}
}

// A fragment reference is the page's own wherever it stands (review6):
// in a comment or a CDATA section that hides a <use> from any reading of
// tags too.
func TestHashRefsContextFree(t *testing.T) {
	for _, src := range []string{
		`<svg><!--<g title="--><use href=#modal /><!--">--></svg>`,
		`<svg><![CDATA[<g title="]]><use href=#modal /><g title=">"]]></svg>`,
		`<svg><![CDATA[<g title="]]><use xlink:href='&#35;modal' /><g title=">"]]></svg>`,
	} {
		h := render(t, "<div>\n"+src+"\n</div>\n", Env{NoStyle: true})
		expectIn(t, h, "#user-content-modal")
		expectNoLiveDefusedRPS(t, h)
	}
}

// hashRefsLive: whether html, decoded, still holds the reference
// "#modal" (review7: each case below must not).
func hashRefsLive(html string) bool {
	return strings.Contains(gohtml.UnescapeString(html), "#modal")
}

// Spaces and control characters before the "#", written raw or as a
// character reference, are stripped by the URL parser: the reference is
// the page's own all the same (review7 R7-1).
func TestHashRefsAfterSpaceOrControl(t *testing.T) {
	for _, lead := range []string{"&#32;", "&#9;", "&Tab;", "&NewLine;", "&#x0A;", "&#13;", "&#1;", "&#x20;", "\x0b", "\x01", " \t"} {
		for _, src := range []string{
			`<svg><use href="` + lead + `#modal"/></svg>`,
			`<svg><use xlink:href='` + lead + `&#35;modal'/></svg>`,
			`<svg><path fill="url(` + lead + `#modal)"/></svg>`,
		} {
			if h := render(t, "<div>\n"+src+"\n</div>\n", Env{}); hashRefsLive(h) || !strings.Contains(h, "#user-content-modal") {
				t.Errorf("%q:\n%s", src, h)
			}
		}
	}
}

// A link with a path may name the page shown (page#modal on the page
// "page", or https://<its host>/…#modal): its fragment is the page's own
// too, unless the link is an upload's, never the page shown (review7
// R7-2).
func TestHashRefsAfterAPath(t *testing.T) {
	for _, src := range []string{
		`<use href="page#modal"/>`, `<use href="/x/page#modal"/>`, `<use href="?q#modal"/>`,
		`<use href="https:page#modal"/>`, `<use href="\\host/page#modal"/>`, `<use href="pa&#9;ge#modal"/>`,
		`<use href="/uploads/../x/page#modal"/>`, `<use href="/uploads/%2E%2e/page#modal"/>`,
		`<use href="/uploads/&#46;&#46;/page#modal"/>`, `<use href="/uploads\..\page#modal"/>`,
		`<use href="/uploads/a&#9;/../../page#modal"/>`, `<use href="https://wiki.example/x/page#modal"/>`,
		`<use href="//wiki.example/x/page#modal"/>`, `<a href="https://example.org/x#modal">x</a>`,
		`<path fill="url(page#modal)"/>`, `<path fill="url('/x/page#modal')"/>`, `<path fill="url(&quot;page#modal&quot;)"/>`,
	} {
		if h := render(t, "<div>\n<svg>"+src+"</svg>\n</div>\n", Env{}); hashRefsLive(h) || !strings.Contains(h, "#user-content-modal") {
			t.Errorf("%q:\n%s", src, h)
		}
	}
	for _, src := range []string{
		`<use href="/uploads/main/s.svg#dot"/>`, `<use href="/uploads/~/ann/.s.svg?v=2#dot"/>`,
		`<path fill="url(/uploads/main/s.svg#dot)"/>`,
	} {
		if h := render(t, "<div>\n<svg>"+src+"</svg>\n</div>\n", Env{}); !strings.Contains(h, src) {
			t.Errorf("%q changed:\n%s", src, h)
		}
	}
}

// An upload's sprite, its link resolved to the upload's URL, keeps its
// fragment: the sprite file's ids are its own.
func TestHashRefsKeepAnUploadsSprite(t *testing.T) {
	uploads := func(h string) (string, bool) {
		name, frag, _ := strings.Cut(h, "#")
		if name != "_assets/s.svg" {
			return "", false
		}
		return "/uploads/main/s.svg#" + frag, true
	}
	h := render(t, "<div>\n<svg><use href=\"_assets/s.svg#dot\"/></svg> <a href='_assets/s.svg#x'>s</a>\n</div>\n", Env{Uploads: uploads})
	expectIn(t, h, `<use href="/uploads/main/s.svg#dot"/>`, `<a href='/uploads/main/s.svg#x'>s</a>`)
}

// An href whose name, "=" or value the raw HTML's end leaves open is
// renamed: the markdown text after it may give it its value (review7
// R7-3); so is a url( left open.
func TestHashRefsHrefLeftOpen(t *testing.T) {
	for _, src := range []string{
		"- <pre></pre><svg><use href\n  = #modal x\n",
		"- <pre></pre><svg><use href\n  =#modal x\n",
		"- <pre></pre><svg><use href=\n  #modal x\n",
		"- <pre></pre><svg><use xlink:href=\"\n  #modal x\n",
		"- <pre></pre><svg style=\"fill:url(\n  #modal);\" x\n",
	} {
		h := strings.NewReplacer("data-defused-xlink:href", "", "data-defused-href", "", "data-defused-url(", "").Replace(render(t, src, Env{}))
		if regexp.MustCompile(`(?i)href|url\(`).MatchString(h) {
			t.Errorf("%q: an href or url( left open:\n%s", src, h)
		}
	}
}

// Values read anew from each "href" may overlap, each to the one ">" at
// the end: past the budget, four times the text's length, an href is
// renamed unread. So of 20,001 values, each nearly as long as the text
// until the last few, at most five are read, whatever the machine's speed.
func TestHashRefsBudgetFailsClosed(t *testing.T) {
	src := "<div>\n<svg><use href=" + strings.Repeat("/href=", 20000) + "#modal></svg>\n</div>\n"
	h := render(t, src, Env{})
	if read := strings.Count(src, "href=") - strings.Count(h, "data-defused-href"); hashRefsLive(h) || read > 5 {
		t.Errorf("live %v, %d values read, want at most 5", hashRefsLive(h), read)
	}
}

// Renders at once each keep their own Env and section numbers, though
// they share pooled goldmark instances.
func TestConcurrentRendersKeepTheirEnv(t *testing.T) {
	var wg sync.WaitGroup
	errs := make(chan string, 64)
	for i := range 64 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slug := fmt.Sprintf("p%d", i)
			html := Markdown("## One\n\ntext\n\n## Two\n", &Env{EditSlug: slug}, false)
			for _, want := range []string{"/edit/" + slug + "?section=1", "/edit/" + slug + "?section=2"} {
				if !strings.Contains(html, want) {
					errs <- fmt.Sprintf("%s: no %s in %s", slug, want, html)
				}
			}
			if strings.Count(html, "?section=") != 2 {
				errs <- slug + ": " + html
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}
