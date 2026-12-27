package web

import (
	"strings"
	"testing"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// Page text helpers (mdtext.go, pages.go): slugs, titles, frontmatter,
// checkboxes. golden_test.go also checks them against Python's answers.

func TestRenderFrontmatterHTML(t *testing.T) {
	t.Parallel()
	if got := renderFrontmatterHTML(mdtext.Frontmatter{}, true, true); got != "" {
		t.Errorf("empty: %q", got)
	}
	both := mdtext.Frontmatter{Tldr: "Summary here", Tags: []string{"work", "urgent"}}
	html := renderFrontmatterHTML(both, true, true)
	if !strings.HasPrefix(html, `<details class="page-frontmatter">`) || strings.Contains(strings.Split(html, "<summary>")[0], " open") {
		t.Errorf("not collapsed: %q", html)
	}
	wikitest.ExpectIn(t, html, `<p class="page-tldr">Summary here</p>`, `class="task-tag page-tag"`,
		`href="/search?q=%23work"`, `href="/search?q=%23urgent"`)
	html = renderFrontmatterHTML(both, false, true)
	wikitest.ExpectIn(t, html, `<p class="page-tldr">Summary here</p>`)
	plaintest.ExpectNot(t, html, "task-tag")
	html = renderFrontmatterHTML(both, true, false)
	wikitest.ExpectIn(t, html, `class="task-tag page-tag"`)
	plaintest.ExpectNot(t, html, "page-tldr")
	if renderFrontmatterHTML(mdtext.Frontmatter{Tags: []string{"work"}}, false, true) != "" ||
		renderFrontmatterHTML(mdtext.Frontmatter{Tldr: "Summary"}, true, false) != "" {
		t.Error("nothing left to show should render nothing")
	}
	html = renderFrontmatterHTML(mdtext.Frontmatter{Tldr: "<script>alert(1)</script>"}, true, true)
	wikitest.ExpectIn(t, html, "&lt;script&gt;")
	plaintest.ExpectNot(t, html, "<script>")
}
func TestRenderTagsPills(t *testing.T) {
	t.Parallel()
	if renderTagsPillsHTML(nil) != "" {
		t.Error("no tags should render nothing")
	}
	wikitest.ExpectIn(t, renderTagsPillsHTML([]string{"work", "urgent"}), `class="task-tag page-tag"`,
		`href="/search?q=%23work"`, `href="/search?q=%23urgent"`)
	// A tag with a space stays a word search.
	wikitest.ExpectIn(t, renderTagsPillsHTML([]string{"my tag"}), `href="/search?q=my+tag"`)
}

// The Nth rendered checkbox is the Nth line the toggle counts.
func TestToggleMatchesRenderedCheckboxes(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	content := "Intro with [x] and [ ] in prose.\n\n- [ ] first\n- plain [ ] item\n  - [x] second (nested)\n" +
		"\n```\n- [ ] in code\n```\n\n1. [ ] third\n> - [ ] fourth\n- [ ] fifth [x] trailing\n"
	html := web(wk).renderMd(&shared.Req{}, content, RenderOpts{})
	if n := strings.Count(html, "task-list-item-checkbox"); n != 5 {
		t.Fatalf("%d checkboxes rendered, want 5", n)
	}
	before := strings.Split(content, "\n")
	for i, label := range []string{"first", "second", "third", "fourth", "fifth"} {
		after := strings.Split(toggle1(wk, content, i), "\n")
		var changed []string
		for j := range before {
			if before[j] != after[j] {
				changed = append(changed, before[j])
			}
		}
		if len(changed) != 1 || !strings.Contains(changed[0], label) {
			t.Errorf("checkbox %d changed %q", i, changed)
		}
	}
}

// toggle1: content with its checkbox idx the other way, ticked or not.
func toggle1(wk *wiki.Wiki, content string, idx int) string {
	for _, on := range []bool{true, false} {
		if got := render.ToggleNthCheckbox(content, idx, on, true, wk.Store.Now(), "", oplog.Logf); got != content {
			return got
		}
	}
	return content
}
