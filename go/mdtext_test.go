package main

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/settingsfile"
)

var sharing = &Req{sharing: true}

// prepare is renderMd up to markdown: code masked, task lists and task refs
// swapped for placeholders, wikilinks' pipes escaped, code back.
func prepare(text string) (string, []tasksEmbed, []string) {
	text, stash := mdtext.MaskCode(text)
	text, embeds := wk.processTasksEmbeds(nil, text, "", false)
	text, refs := maskTaskRefs(text)
	return mdtext.UnmaskCode(escapeWikilinkPipes(text), stash), embeds, refs
}

// testWiki gives the test a wiki of its own: a fresh folder with these pages
// (slug → text; pages under secret/ are not for sharing), and wk a new Wiki
// with its config pointed at it and its settings, which keeps nothing of the
// tests before.
// When the test ends, what its wiki still had running has ended, and the
// wiki before is back.
func testWiki(t testing.TB, pages map[string]string) {
	t.Helper()
	dir := t.TempDir()
	for slug, text := range pages {
		p := filepath.Join(dir, filepath.FromSlash(slug)+".md")
		_ = os.MkdirAll(filepath.Dir(p), 0o777)
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if err := settingsfile.Write(filepath.Join(dir, ".zone", "config"), "noshare = #noshare, secret/\n"); err != nil {
		t.Fatal(err)
	}
	c, s, err := wk.loadConfig(func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] })
	if err != nil {
		t.Fatal(err)
	}
	c.GitEnabled = false
	oldWiki := wk
	wk = newWiki()
	wk.clock = oldWiki.clock // the time a test set before it made its wiki
	wk.cfg = c
	wk.current.Store(s)
	// A pack a commit of the test started (packSoon), and a settings change
	// waiting for the requests running, end in this wiki, not in whatever
	// wiki is served next, and before the folder goes.
	t.Cleanup(func() {
		packed(10 * time.Second)
		wk.draining.Wait()
		// The mark that follows a commit of task files (noteTaskCommit) is
		// not written into a folder that is about to go.
		wk.tasksSetUp.Lock()
		wk.tasksSetUp.wiki = ""
		if wk.tasksSetUp.timer != nil {
			wk.tasksSetUp.timer.Stop()
		}
		wk.tasksSetUp.Unlock()
		wk = oldWiki
	})
}

// keepConfig: the wiki's config is put back when the test ends, for a test
// without a wiki of its own (testWiki) that runs a command (zonewiki user,
// group, config): the command points the config at the wiki it opens.
func keepConfig(t testing.TB) {
	w, c := wk, wk.cfg
	t.Cleanup(func() { w.cfg = c })
}
func TestWikilinks(t *testing.T) {
	testWiki(t, nil)
	slugs := map[string]bool{"index": true, "notes/my-page": true, "secret": true, "Odd Name": true}
	cases := map[string]string{
		"[[Notes/My Page]]":          `<a href="/page/notes/my-page" class="wikilink">Notes/My Page</a>`,
		"[[notes/my-page|the page]]": `<a href="/page/notes/my-page" class="wikilink">the page</a>`,
		"[[Missing <b>]]":            `<a href="/page/missing-b" class="wikilink wikilink-missing">Missing &lt;b&gt;</a>`,
		// A label is a link's text: markdown in it renders.
		"[[index#Über **all** `x`]]": `<a href="/page/index#über-all-x" class="wikilink">index › Über <strong>all</strong> <code>x</code></a>`,
		"[[#Here [[x]]]]":            `[[#Here <a href="/page/x" class="wikilink wikilink-missing">x</a>]]`,
		"[[#Section one]]":           `<a href="#section-one" class="wikilink">Section one</a>`,
		"[[secret|words stay]]":      `<span class="wikilink-hidden">words stay</span>`,
		"[[Odd Name]]":               `<a href="/page/Odd%20Name" class="wikilink">Odd Name</a>`,
		"[[it's]]":                   `<a href="/page/it-s" class="wikilink wikilink-missing">it's</a>`,
		"see ![[index]]":             `see !<a href="/page/index" class="wikilink">index</a>`,
		"*[[index]]*":                `<em><a href="/page/index" class="wikilink">index</a></em>`,
		// What isn't text keeps its [[…]]: code, math, an HTML attribute.
		"`[[index]]` $[[x]]$ <span title=\"[[index]]\">t</span>": `<code>[[index]]</code> <span class="math math-inline">[[x]]</span> <span title="[[index]]">t</span>`,
		"[[a\nb]]": "[[a\nb]]",
	}
	for in, want := range cases {
		got := wk.markdown(escapeWikilinkPipes(in), &Env{Wikilink: wk.wikilinker(sharing, slugs, "")}, true)
		if got != want {
			t.Errorf("%s:\n got %s\nwant %s", in, got, want)
		}
	}
	// Without Env.Wikilink, a wikilink is its text.
	if got := wk.markdown("[[index]]", &Env{}, true); got != "[[index]]" {
		t.Errorf("no Wikilink: %s", got)
	}
}

// A table splits its rows at |, not a wikilink's.
func TestWikilinkInTable(t *testing.T) {
	testWiki(t, nil)
	src := "| a | b |\n|---|---|\n| [[index|Home]] | [[x#S|y]] `p\\|q` |\n"
	got := wk.markdown(escapeWikilinkPipes(src), &Env{Wikilink: wk.wikilinker(nil, map[string]bool{"index": true}, "")}, false)
	for _, want := range []string{
		`<td><a href="/page/index" class="wikilink">Home</a></td>`,
		`<td><a href="/page/x#s" class="wikilink wikilink-missing">y</a> <code>p|q</code></td>`,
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
	testWiki(t, nil)
	env := &Env{Wikilink: wk.wikilinker(nil, map[string]bool{"page": true}, "")}
	for src, want := range map[string]string{
		"<span title=\"[[a|b]]\">t</span>\n": `<span title="[[a|b]]">t</span>`,
		// An HTML block's text: links, as before; its attributes: as written.
		"<div title=\"[[page|x]]\">\n[[page|Label]]\n</div>\n": `<div title="[[page|x]]">` + "\n" + `<a href="/page/page" class="wikilink">Label</a>`,
		"    [[a|b]]\n":                      "<pre><code>[[a|b]]",
		"[[page|\nLabel]]\n\n| x |\n|---|\n": "[[page|\nLabel]]",
	} {
		got := wk.markdown(escapeWikilinkPipes(src), env, false)
		if !strings.Contains(got, want) || strings.Contains(got, `\|`) {
			t.Errorf("%q:\n%s\nwant %s", src, got, want)
		}
	}
}

// A heading's id has a wikilink's label, as [[Page#Section]] makes it.
func TestWikilinkInHeading(t *testing.T) {
	testWiki(t, nil)
	got := wk.markdown("## See [[index|the **home**]]\n", &Env{Wikilink: wk.wikilinker(nil, map[string]bool{"index": true}, "")}, false)
	if want := mdtext.SectionAnchor("See [[index|the **home**]]"); !strings.Contains(got, `id="`+want+`"`) || want != "see-the-home" {
		t.Errorf("%s (want id %s)", got, want)
	}
}

// Code is masked: [[…]] in it stays as written.
func TestPrepareMasksCode(t *testing.T) {
	testWiki(t, nil)
	src := "`[[index]]` ``a`[[tasks:]]`b`` [[index]]\n```\n[[tasks:]] [[task:abcd1234]]\n```\n````x\n```\n[[index]]\n````\n"
	text, embeds, refs := prepare(src)
	want := src
	if text != want || embeds != nil || refs != nil {
		t.Errorf("got %q %v %v", text, embeds, refs)
	}
}
func TestPreparePlaceholders(t *testing.T) {
	testWiki(t, nil)
	mustList(t, "", "work", false)
	text, embeds, refs := prepare("[[tasks:]] [[TASKS: list=work]] [[task:ABCD-1234]]\u00a0[[tasks:\u00a0view=x]]")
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
	testWiki(t, nil)
	for _, in := range []string{"x \ue0005\ue001 y", "`code` \ue0000\ue001 \ue000١\ue001"} {
		if text, _, _ := prepare(in); text != in {
			t.Errorf("got %q", text)
		}
	}
	text, _, refs := prepare("\ue0020\ue003 [[task:ABCD1234]]")
	if text != "\ue0020\ue003 \ue0021\ue003" || !reflect.DeepEqual(refs, []string{"\ue0020\ue003", "abcd1234"}) {
		t.Errorf("got %q %q", text, refs)
	}
}

// The Nth checkbox is the Nth task line, frontmatter and code aside.
// A checkbox line's key stays when it is ticked and unticked (stamps and
// all), and differs from another line's.
func TestTaskLineKeys(t *testing.T) {
	text := "---\n- [ ] not one\n---\n- [ ] a\n```\n- [ ] code\n```\n> - [x] b <!--t:2026-01-01T10:00:00 d:2026-01-02T10:00:00-->\n- [ ] c\n"
	keys := wk.taskLineKeys(text)
	if len(keys) != 3 || keys[0] == keys[1] || keys[1] == keys[2] || len(keys[0]) != 8 {
		t.Fatalf("%v", keys)
	}
	for i := range keys {
		ticked := wk.taskLineKeys(wk.toggleNthCheckbox(text, i, true, wk.now()))
		if !slices.Equal(ticked, keys) {
			t.Errorf("toggling %d: %v, was %v", i, ticked, keys)
		}
	}
}
func TestToggleNthCheckbox(t *testing.T) {
	text := "---\n- [ ] not one\n---\n- [ ] a\n```\n- [ ] code\n```\n> - [x] b <!--t:2026-01-01T10:00:00 d:2026-01-02T10:00:00-->\n- [ ]\n"
	got := wk.toggleNthCheckbox(text, 1, true, wk.now())
	if !strings.Contains(got, "> - [ ] b <!--t:2026-01-01T10:00:00-->\n") {
		t.Errorf("untick: %q", got)
	}
	got = wk.toggleNthCheckbox(text, 0, true, wk.now())
	if !strings.Contains(got, "- [x] a <!--d:") || wk.toggleNthCheckbox(text, 2, true, wk.now()) != text {
		t.Errorf("tick: %q", got)
	}
}
