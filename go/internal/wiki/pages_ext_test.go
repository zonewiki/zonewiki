package wiki_test

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The wiki's pages (pages.go): listing, safe paths, link targets and
// backlinks, renames' references; and the tasks syntax's tag rules.

func TestIterPagesSkipsUnderscoreAndHiddenFolders(t *testing.T) {
	t.Parallel()
	pages := map[string]string{"index": "# Home\n", "top": "# Top\n", "a/b/deep": "# Deep\n"}
	for _, skipped := range []string{"_assets/x", ".leaf/y", ".zone/y", ".git/objects/z", "a/_drafts/w", "a/.hidden/v"} {
		pages[skipped] = "# no\n"
	}
	wk := wikitest.New(t, pages)
	var slugs []string
	for _, p := range wk.IterPages() {
		slugs = append(slugs, p.Slug)
		if filepath.Ext(p.Path) != ".md" {
			t.Errorf("not a page: %s", p.Path)
		}
	}
	sort.Strings(slugs)
	if !reflect.DeepEqual(slugs, []string{"a/b/deep", "index", "top"}) {
		t.Errorf("pages %q", slugs)
	}
	// What IterPages skips no route reads or writes; a page named _x is fine.
	for _, slug := range []string{".leaf/index/n", ".zone/index/n", ".git/n", "_tasks/n", "a/_drafts/n", "a/.hidden/n", "a/../.leaf/n"} {
		if wk.SafePath(slug) != "" {
			t.Errorf("SafePath(%q) allowed", slug)
		}
	}
	for _, slug := range []string{"_notes", "a/_notes"} {
		if wk.SafePath(slug) == "" {
			t.Errorf("SafePath(%q) refused", slug)
		}
	}
}

func TestPlainTaskTitle(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"a < b & c":                   "a < b & c",
		"[[My Page]]":                 "My Page",
		"[[my-page|Label]]":           "Label",
		"see [x](/page/foo) now":      "see x now",
		"read [x](https://e.x) today": "read x today", // a pasted URL with its name: the label
		"[](https://e.x)":             "https://e.x",
	} {
		if got := mdtext.PlainTaskTitle(in); got != want {
			t.Errorf("mdtext.PlainTaskTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNewTaskTags(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string][]string{
		"list=Shop tag=weekly,food": {"weekly", "food"}, // its list is no tag
		"tag=work,-mary":            {"work"},
		"list=task tag=a|b":         nil,
		"":                          nil,
		"tag=weekly new=Milk,eggs":  {"Milk", "eggs"}, // new= in place of the filter's
	} {
		if got := tasksyntax.NewTaskTags(tasksyntax.ParseTasksParams(raw)); len(got)+len(want) > 0 && !reflect.DeepEqual(got, want) {
			t.Errorf("NewTaskTags(%q) = %q, want %q", raw, got, want)
		}
	}
}

// An embed's tag= on the server (the due count), as tasks-core.js reads it.
func TestTagParamMatches(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		raw  string
		tags []string
		want bool
	}{
		{"", []string{"a"}, true}, {"a", []string{"A", "b"}, true}, {"a,b", []string{"a"}, false}, {"a,b", []string{"a", "b"}, true},
		{"a,-b", []string{"a", "b"}, false}, {"a,-b", []string{"a"}, true}, {"a|b", []string{"b"}, true}, {"a|b", []string{"c"}, false},
	} {
		if got := tasksyntax.TagParamMatches(&access.Task{Tags: c.tags}, c.raw); got != c.want {
			t.Errorf("tag=%q on %v: %v", c.raw, c.tags, got)
		}
	}
}

// Markdown links count as links (backlinks, renames): [x](slug),
// [x](slug.md), [x](/page/slug), with an anchor or a title; not URLs.
func TestMarkdownLinksAreBacklinks(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{
		"ivo-petrenko": "# Ivo Petrenko\n", "signals": "# Signals\n", "people/ivo": "# Ivo\n", "golf": "# Golf\n",
		"state": "# State\n\n## Team\n\n- Kim\n  - [Ivo](ivo-petrenko)\n    - [ ] task\n[[Signals]]\n" +
			"[Ivo](/page/people/ivo#role \"Ivo\") and [x](/page/)\n[Ghost](nonexistent-page)\n[l](https://example.com/golf)\n",
		"a": "# A\n\n[Golf](golf.md#werkstatt)\n",
		"b": "# B\n\n[Golf](golf \"the car\")\n",
	})
	targets := pagefiles.PageLinkTargets(pageText(t, wk, "state"), "state")
	for _, want := range []string{"ivo-petrenko", "signals", "people/ivo"} {
		if !targets[want] {
			t.Errorf("%s not a target of state: %v", want, targets)
		}
	}
	if targets["golf"] {
		t.Error("an external URL is a target of state")
	}
	backlinks := func(slug string) []string {
		var out []string
		for _, b := range wk.FindBacklinks(slug) {
			out = append(out, b.Slug)
		}
		return out
	}
	if got := backlinks("ivo-petrenko"); !reflect.DeepEqual(got, []string{"state"}) {
		t.Errorf("backlinks of ivo-petrenko %q", got)
	}
	if got := backlinks("people/ivo"); !reflect.DeepEqual(got, []string{"state"}) || wk.AllBacklinkCounts(nil)["people/ivo"] != 1 {
		t.Errorf("backlinks of people/ivo %q", got)
	}
	if got := backlinks("golf"); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("backlinks of golf %q", got)
	}
}

func pageText(t *testing.T, wk *wiki.Wiki, slug string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(wk.Cfg.Data, slug+".md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRelInside(t *testing.T) {
	t.Parallel()
	for p, want := range map[string]string{"/w": ".", "/w/a/b.md": "a/b.md", "/w/..x/c": "..x/c"} {
		if rel, ok := pagefiles.RelInside("/w", p); !ok || rel != want {
			t.Errorf("RelInside(/w, %s) = %q, %v", p, rel, ok)
		}
	}
	for _, p := range []string{"/", "/x", "/w/../x", "/wiki"} {
		if _, ok := pagefiles.RelInside("/w", p); ok {
			t.Errorf("RelInside(/w, %s) inside", p)
		}
	}
}

func TestRetag(t *testing.T) {
	t.Parallel()
	got := tasksyntax.Retag([]string{"Work", "home"}, []string{"work", "New", "new"}, []string{"HOME"})
	if !reflect.DeepEqual(got, []string{"Work", "New"}) {
		t.Errorf("retag: %q", got)
	}
	if got := tasksyntax.Retag(nil, nil, nil); got == nil || len(got) != 0 {
		t.Errorf("retag of nothing: %#v", got)
	}
}
