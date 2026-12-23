package render

import (
	"reflect"
	"strings"
	"testing"
	"zonewiki/internal/mdtext"
)

// A section's new text goes in its place, found by its number or, moved,
// by its heading; a section not told apart adds the text at the end and
// replaces nothing.
func TestSpliceIntoPage(t *testing.T) {
	t.Parallel()
	page := "pré\n\n## A\n\nä\n\n## Twin\n\n## B\n\nb\n\n## Twin\n"
	cases := []struct {
		idx           int
		heading, text string
		want          string
		ok            bool
	}{
		{1, "## A", "## A\n\nnew\n\n", "pré\n\n## A\n\nnew\n\n## Twin\n\n## B\n\nb\n\n## Twin\n", true},
		{3, "## A", "## A\n\nnew\n\n", "pré\n\n## A\n\nnew\n\n## Twin\n\n## B\n\nb\n\n## Twin\n", true},
		{4, "## Twin", "## Twin\n\nlast\n", "pré\n\n## A\n\nä\n\n## Twin\n\n## B\n\nb\n\n## Twin\n\nlast\n", true},
		{1, "## Twin", "## Twin\n\nx\n", page + "\n## Twin\n\nx\n", false},
		{1, "## Gone", "## Gone\n\nx\n\n\n", page + "\n## Gone\n\nx\n", false},
	}
	for _, c := range cases {
		got, ok := SpliceIntoPage(page, c.idx, c.heading, c.text)
		if got != c.want || ok != c.ok {
			t.Errorf("SpliceIntoPage(%d, %q) = %q %v, want %q %v", c.idx, c.heading, got, ok, c.want, c.ok)
		}
	}
}

// A key per ## and ### section, from its heading line as written.
func TestSectionKeys(t *testing.T) {
	t.Parallel()
	page := "---\ntitle: x\n---\n# T\n\n## A\n\n### B *b*\n\n#### C\n\nSetext\n---\n\n```\n## code\n```\n"
	want := []string{HeadingKey("## A"), HeadingKey("### B *b*"), HeadingKey("Setext")}
	if got := SectionKeys(page, PageHeadings(page)); !reflect.DeepEqual(got, want) {
		t.Errorf("SectionKeys = %v, want %v", got, want)
	}
	if got := SectionKeys("# T\n\ntext\n", PageHeadings("# T\n\ntext\n")); got != nil {
		t.Errorf("no sections: %v", got)
	}
}

// Where each box's mark (the character between its brackets) is, in UTF-16 units as a browser counts them;
// a page's frontmatter holds none, a task's notes' leading --- block does.
func TestTaskMarkOffsets(t *testing.T) {
	t.Parallel()
	text := "é 𝄞\n- [ ] a\n```\n- [ ] no\n```\n  - [x] b\n"
	if got := TaskMarkOffsets(text, true, noProblem(t)); !reflect.DeepEqual(got, []int{8, 35}) {
		t.Errorf("offsets %v", got)
	}
	fm := "---\n- [ ] one\n---\n- [ ] two\n"
	if got := TaskMarkOffsets(fm, true, noProblem(t)); !reflect.DeepEqual(got, []int{21}) {
		t.Errorf("with frontmatter %v", got)
	}
	if got := TaskMarkOffsets(fm, false, noProblem(t)); !reflect.DeepEqual(got, []int{7, 21}) {
		t.Errorf("notes %v", got)
	}
	if got := TaskMarkOffsets("no boxes\n", true, noProblem(t)); got == nil || len(got) != 0 {
		t.Errorf("none: %v", got)
	}
}

// A wikilink's | is escaped in a table only, where it would split a cell.
func TestEscapeWikilinkPipes(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"| a | b |\n|---|:-:|\n| [[P|l]] | x |\n\n[[R|n]] after\n": "| a | b |\n|---|:-:|\n| [[P\\|l]] | x |\n\n[[R|n]] after\n",
		"[[P|l]] - no table\n":     "[[P|l]] - no table\n",
		"[[P|l]]\n\n|---|\n":       "[[P|l]]\n\n|---|\n",
		"[[P]] and [[Q]]\n|---|\n": "[[P]] and [[Q]]\n|---|\n",
		"no pipe - here\n":         "no pipe - here\n",
		"[[P|l]] no dash\n":        "[[P|l]] no dash\n",
	} {
		if got := EscapeWikilinkPipes(in); got != want {
			t.Errorf("EscapeWikilinkPipes(%q) = %q, want %q", in, got, want)
		}
	}
	// Code is the caller's to mask (web's renderMd does): its text stays.
	table := "| a |\n|---|\n| `[[P|l]]` [[Q|m]] |\n"
	masked, stash := mdtext.MaskCode(table)
	if got := mdtext.UnmaskCode(EscapeWikilinkPipes(masked), stash); got != "| a |\n|---|\n| `[[P|l]]` [[Q\\|m]] |\n" {
		t.Errorf("code in a table: %q", got)
	}
}

// A wikilink is Env.Wikilink's HTML around its label, rendered; without
// Env.Wikilink it is its text. In a table its | needs EscapeWikilinkPipes first.
func TestWikilinks(t *testing.T) {
	t.Parallel()
	link := func(inner string) (string, string, string) {
		page, label, _ := strings.Cut(inner, "|")
		if label == "" {
			label = page
		}
		return `<a href="/` + page + `">`, label, "</a>"
	}
	// A code span in a label shows its text as typed (N7).
	code := render(t, "[[P|`it's \"a<b\" &amp;`]]", Env{Wikilink: link, Logf: noProblem(t)})
	expectIn(t, code, `<a href="/P"><code>it&#39;s &quot;a&lt;b&quot; &amp;amp;</code></a>`)
	got := render(t, EscapeWikilinkPipes("[[P|*em* label]] [[Q|a<b]] [[R|it's]] `[[S]]`\n\n| a | b |\n|---|---|\n| [[T|t]] | x |\n"), Env{Wikilink: link, Logf: noProblem(t)})
	expectIn(t, got, `<a href="/P"><em>em</em> label</a>`, `<a href="/Q">a&lt;b</a>`, `<a href="/R">it&#39;s</a>`,
		"<code>[[S]]</code>", `<td><a href="/T">t</a></td>`)
	got = render(t, "[[P|label]]\n", Env{Logf: noProblem(t)})
	expectIn(t, got, "[[P|label]]")
	expectNot(t, got, "<a")
	// None in an indented block, nor an escaped one.
	got = render(t, "text\n\n    [[P]]\n\n\\[[Q]]\n", Env{Wikilink: link, Logf: noProblem(t)})
	expectIn(t, got, "[[P]]", "[[Q]]")
	expectNot(t, got, "<a")
}

// @name is a chip for a user it tells, marked for the reader; else text,
// and never inside a mail address.
func TestMentions(t *testing.T) {
	t.Parallel()
	mention := func(name string) (bool, bool) { return name == "bob" || name == "me", name == "me" }
	got := render(t, "hi @Bob, (@me) and @nobody, mail a@bob.x, @-x\n", Env{Mention: mention, Logf: noProblem(t)})
	expectIn(t, got, `<span class="mention">@Bob</span>`, `(<span class="mention mention-me" title="That is you">@me</span>)`,
		"and @nobody,", "a@bob.x", "@-x")
	if n := strings.Count(got, "<span"); n != 2 {
		t.Errorf("%d chips: %s", n, got)
	}
	got = render(t, "hi @bob\n", Env{Logf: noProblem(t)})
	expectIn(t, got, "hi @bob")
	expectNot(t, got, "<span")
}

// The wikilinks in an HTML block's text are links; in its tags' attributes
// they stay as written.
func TestWikilinksInHTML(t *testing.T) {
	t.Parallel()
	link := func(inner string) (string, string, string) { return `<a href="/` + inner + `">`, inner, "</a>" }
	got := render(t, "<div title=\"[[X]]\">\nsee [[P]]\n</div>\n", Env{Wikilink: link, Logf: noProblem(t)})
	expectIn(t, got, `<div title="[[X]]">`, `see <a href="/P">P</a>`)
	got = render(t, "<div>\nsee [[P]]\n</div>\n", Env{Logf: noProblem(t)})
	expectIn(t, got, "see [[P]]")
}

// "On this page": a heading's label keeps emphasis, code, math, a
// wikilink's label and a strikethrough; images and raw HTML tags don't come
// in (the text between the tags does).
func TestTOCLabels(t *testing.T) {
	t.Parallel()
	var toc []TOCEntry
	render(t, "# Title\n\n## A *em* `c` $x$ [[P|lab]] ~~del~~ ![img](x.png) <b>raw</b>\n\n### B **s** <https://e.x>\n\n#### Not listed\n",
		Env{TOC: &toc, Logf: noProblem(t)})
	if len(toc) != 2 || toc[0].Level != 2 || toc[1].Level != 3 {
		t.Fatalf("toc %+v", toc)
	}
	expectIn(t, toc[0].Label, "<em>em</em>", "<code>c</code>", `<span class="math math-inline">x</span>`, "lab", "<del>del</del>")
	expectNot(t, toc[0].Label, "img", "<b>", "</b>")
	expectIn(t, toc[1].Label, "<strong>s</strong>", "https://e.x")
}

// The host an image would load from; Zonewiki's own paths and data: have none.
func TestURLHost(t *testing.T) {
	t.Parallel()
	cases := []struct {
		href, host string
		ok         bool
	}{
		{"https://user@Ex.com:8080/x?y", "Ex.com:8080", true},
		{"HTTP://a.b\\c", "a.b", true},
		{"//cdn.x/a", "cdn.x", true},
		{"http:a.b#x", "a.b", true},
		{"/page/x", "", false},
		{"data:image/png;base64,AA", "", false},
		{"https:///x", "x", true}, // as a browser reads it: asked about x
		{"javascript://x.y/", "", false},
	}
	for _, c := range cases {
		if host, ok := urlHost(c.href); host != c.host || ok != c.ok {
			t.Errorf("urlHost(%q) = %q %v, want %q %v", c.href, host, ok, c.host, c.ok)
		}
	}
}
