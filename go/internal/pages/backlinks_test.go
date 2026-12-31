package pages

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/store/storetest"
)

// The pages (pages.go): listing, safe paths, link targets and
// backlinks, renames' references; and the tasks syntax's tag rules.

// Markdown links count as links (backlinks, renames): [x](slug),
// [x](slug.md), [x](/page/slug), with an anchor or a title; not URLs.
func TestMarkdownLinksAreBacklinks(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{
		"main/ivo-petrenko": "# Ivo Petrenko\n", "main/signals": "# Signals\n", "main/people/ivo": "# Ivo\n", "main/golf": "# Golf\n",
		"main/state": "# State\n\n## Team\n\n- Kim\n  - [Ivo](ivo-petrenko)\n    - [ ] task\n[[Signals]]\n" +
			"[Ivo](/page/main/people/ivo#role \"Ivo\") and [x](/page/)\n[Ghost](nonexistent-page)\n[l](https://example.com/golf)\n",
		"main/a": "# A\n\n[Golf](golf.md#werkstatt)\n",
		"main/b": "# B\n\n[Golf](golf \"the car\")\n",
	})
	targets := pagefiles.PageLinkTargets(pageText(t, cn, "main/state"), cn.LinksFrom("main/state"), cn.Kinds)
	for _, want := range []string{"main/ivo-petrenko", "main/signals", "main/people/ivo"} {
		if !targets[want] {
			t.Errorf("%s not a target of state: %v", want, targets)
		}
	}
	if targets["main/golf"] {
		t.Error("an external URL is a target of state")
	}
	backlinks := func(slug string) []string {
		var out []string
		refs, _, _ := cn.Backlinks(nil, slug)
		for _, b := range refs {
			out = append(out, b.Slug)
		}
		return out
	}
	if got := backlinks("main/ivo-petrenko"); !reflect.DeepEqual(got, []string{"main/state"}) {
		t.Errorf("backlinks of ivo-petrenko %q", got)
	}
	counts, unread := cn.AllBacklinkCounts(nil)
	if got := backlinks("main/people/ivo"); !reflect.DeepEqual(got, []string{"main/state"}) || counts["main/people/ivo"] != 1 || unread != nil {
		t.Errorf("backlinks of people/ivo %q, counted %d, unread %v", got, counts["main/people/ivo"], unread)
	}
	if got := backlinks("main/golf"); !reflect.DeepEqual(got, []string{"main/a", "main/b"}) {
		t.Errorf("backlinks of golf %q", got)
	}
}

func pageText(t *testing.T, cn *Pages, slug string) string {
	t.Helper()
	if storetest.KeptWhole() {
		text, _, err := cn.PageStore().Read(context.Background(), slug)
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	b, err := os.ReadFile(filepath.Join(cn.Cfg.Data, slug+".md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
