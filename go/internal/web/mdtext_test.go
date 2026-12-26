package web

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

var sharing = &shared.Req{Sharing: true}

// prepare is renderMd up to markdown: code masked, task lists and task refs
// swapped for placeholders, wikilinks' pipes escaped, code back.
func prepare(wk *wiki.Wiki, text string) (string, []tasksEmbed, []string) {
	text, stash := mdtext.MaskCode(text)
	text, embeds := web(wk).processTasksEmbeds(nil, text, "", false)
	text, refs := web(wk).maskTaskRefs(text)
	return mdtext.UnmaskCode(render.EscapeWikilinkPipes(text), stash), embeds, refs
}

// web gives the test the web layer of its wiki: what serves wk's routes,
// whose methods are the handlers and the views (server.go).
func web(wk *wiki.Wiki) *Server { return newServer(wk) }

// withUser: r as asked by the user name themselves, straight to a handler,
// past the checks (which say what it was let in under: letIn).
func withUser(r *http.Request, name string) *http.Request {
	return withAsker(r, access.AsUser(name), "")
}

func TestWikilinks(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	slugs := map[string]bool{"main/index": true, "main/notes/my-page": true, "main/secret": true, "main/Odd Name": true}
	cases := map[string]string{
		"[[Notes/My Page]]":          `<a href="/page/main/notes/my-page" class="wikilink">Notes/My Page</a>`,
		"[[notes/my-page|the page]]": `<a href="/page/main/notes/my-page" class="wikilink">the page</a>`,
		"[[Missing <b>]]":            `<a href="/page/main/missing-b" class="wikilink wikilink-missing">Missing &lt;b&gt;</a>`,
		// A label is a link's text: markdown in it renders.
		"[[index#Über **all** `x`]]": `<a href="/page/main/index#über-all-x" class="wikilink">index › Über <strong>all</strong> <code>x</code></a>`,
		"[[#Here [[x]]]]":            `[[#Here <a href="/page/main/x" class="wikilink wikilink-missing">x</a>]]`,
		"[[#Section one]]":           `<a href="#section-one" class="wikilink">Section one</a>`,
		"[[secret|words stay]]":      `<span class="wikilink-hidden">words stay</span>`,
		"[[Odd Name]]":               `<a href="/page/main/Odd%20Name" class="wikilink">Odd Name</a>`,
		"[[it's]]":                   `<a href="/page/main/it-s" class="wikilink wikilink-missing">it&#39;s</a>`,
		"see ![[index]]":             `see !<a href="/page/main/index" class="wikilink">index</a>`,
		"*[[index]]*":                `<em><a href="/page/main/index" class="wikilink">index</a></em>`,
		// What isn't text keeps its [[…]]: code, math, an HTML attribute.
		"`[[index]]` $[[x]]$ <span title=\"[[index]]\">t</span>": `<code>[[index]]</code> <span class="math math-inline">[[x]]</span> <span title="[[index]]">t</span>`,
		"[[a\nb]]": "[[a\nb]]",
	}
	for in, want := range cases {
		got := web(wk).markdown(nil, render.EscapeWikilinkPipes(in), &render.Env{Wikilink: web(wk).wikilinker(sharing, slugs, place.FromSpace("main"), "")}, true)
		if got != want {
			t.Errorf("%s:\n got %s\nwant %s", in, got, want)
		}
	}
	// Without render.Env.Wikilink, a wikilink is its text.
	if got := web(wk).markdown(nil, "[[index]]", &render.Env{}, true); got != "[[index]]" {
		t.Errorf("no Wikilink: %s", got)
	}
}

// A table splits its rows at |, not a wikilink's.
func TestWikilinkInTable(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	src := "| a | b |\n|---|---|\n| [[index|Home]] | [[x#S|y]] `p\\|q` |\n"
	got := web(wk).markdown(nil, render.EscapeWikilinkPipes(src), &render.Env{Wikilink: web(wk).wikilinker(nil, map[string]bool{"main/index": true}, place.FromSpace("main"), "")}, false)
	for _, want := range []string{
		`<td><a href="/page/main/index" class="wikilink">Home</a></td>`,
		`<td><a href="/page/main/x#s" class="wikilink wikilink-missing">y</a> <code>p|q</code></td>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("%s\nwant %s", got, want)
		}
	}
	if strings.Count(got, "<td>") != 2 {
		t.Errorf("cells: %s", got)
	}
}

// Outside a table a wikilink's | stays as written: in raw HTML, an HTML
// block, code, across a line break.
func TestWikilinkPipesOnlyInTables(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	env := &render.Env{Wikilink: web(wk).wikilinker(nil, map[string]bool{"main/page": true}, place.FromSpace("main"), "")}
	for src, want := range map[string]string{
		"<span title=\"[[a|b]]\">t</span>\n": `<span title="[[a|b]]">t</span>`,
		// An HTML block's text: links, as before; its attributes: as written.
		"<div title=\"[[page|x]]\">\n[[page|Label]]\n</div>\n": `<div title="[[page|x]]">` + "\n" + `<a href="/page/main/page" class="wikilink">Label</a>`,
		"    [[a|b]]\n":                      "<pre><code>[[a|b]]",
		"[[page|\nLabel]]\n\n| x |\n|---|\n": "[[page|\nLabel]]",
	} {
		got := web(wk).markdown(nil, render.EscapeWikilinkPipes(src), env, false)
		if !strings.Contains(got, want) || strings.Contains(got, `\|`) {
			t.Errorf("%q:\n%s\nwant %s", src, got, want)
		}
	}
}

// A heading's id has a wikilink's label, as [[Page#Section]] makes it.
func TestWikilinkInHeading(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	got := web(wk).markdown(nil, "## See [[index|the **home**]]\n", &render.Env{Wikilink: web(wk).wikilinker(nil, map[string]bool{"main/index": true}, place.FromSpace("main"), "")}, false)
	if want := mdtext.SectionAnchor("See [[index|the **home**]]"); !strings.Contains(got, `id="`+want+`"`) || want != "see-the-home" {
		t.Errorf("%s (want id %s)", got, want)
	}
}

// Code is masked: [[…]] in it stays as written.
func TestPrepareMasksCode(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	src := "`[[index]]` ``a`[[tasks:]]`b`` [[index]]\n```\n[[tasks:]] [[task:abcd1234]]\n```\n````x\n```\n[[index]]\n````\n"
	text, embeds, refs := prepare(wk, src)
	want := src
	if text != want || embeds != nil || refs != nil {
		t.Errorf("got %q %v %v", text, embeds, refs)
	}
}
func TestPreparePlaceholders(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		wikitest.MustList(ph, t, wk, "", "work", false)
	})
	text, embeds, refs := prepare(wk, "[[tasks:]] [[TASKS: list=work]] [[task:ABCD-1234]]\u00a0[[tasks:\u00a0view=x]]")
	if text != "ZONETASKSPLACEHOLDER_0 ZONETASKSPLACEHOLDER_1 \ue0020\ue003\u00a0ZONETASKSPLACEHOLDER_2" {
		t.Errorf("text %q", text)
	}
	if len(embeds) != 3 || !strings.Contains(embeds[1].html, `data-init-list="work"`) ||
		!strings.Contains(embeds[2].html, `id="tasks-app-2"`) || !reflect.DeepEqual(refs, []string{"abcd-1234"}) {
		t.Errorf("embeds %d, refs %q", len(embeds), refs)
	}
}

// A page's own text like our tokens comes back as written.
func TestTextLikeTokens(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	for _, in := range []string{"x \ue0005\ue001 y", "`code` \ue0000\ue001 \ue000١\ue001"} {
		if text, _, _ := prepare(wk, in); text != in {
			t.Errorf("got %q", text)
		}
	}
	text, _, refs := prepare(wk, "\ue0020\ue003 [[task:ABCD1234]]")
	if text != "\ue0020\ue003 \ue0021\ue003" || !reflect.DeepEqual(refs, []string{"\ue0020\ue003", "abcd1234"}) {
		t.Errorf("got %q %q", text, refs)
	}
}
