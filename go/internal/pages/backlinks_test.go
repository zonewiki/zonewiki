package pages

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/store"
)

// The pages (pages.go): listing, safe paths, link targets and
// backlinks, renames' references; and the tasks syntax's tag rules.

// Markdown links count as links (backlinks, renames): [x](slug),
// [x](slug.md), [x](/page/slug), with an anchor or a title; not URLs.
func TestMarkdownLinksAreBacklinks(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{
		"ivo-petrenko": "# Ivo Petrenko\n", "signals": "# Signals\n", "people/ivo": "# Ivo\n", "golf": "# Golf\n",
		"state": "# State\n\n## Team\n\n- Kim\n  - [Ivo](ivo-petrenko)\n    - [ ] task\n[[Signals]]\n" +
			"[Ivo](/page/people/ivo#role \"Ivo\") and [x](/page/)\n[Ghost](nonexistent-page)\n[l](https://example.com/golf)\n",
		"a": "# A\n\n[Golf](golf.md#werkstatt)\n",
		"b": "# B\n\n[Golf](golf \"the car\")\n",
	})
	targets := pagefiles.PageLinkTargets(pageText(t, cn, "state"), cn.LinksFrom("state"), cn.Kinds)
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
		for _, b := range cn.FindBacklinks(slug) {
			out = append(out, b.Slug)
		}
		return out
	}
	if got := backlinks("ivo-petrenko"); !reflect.DeepEqual(got, []string{"state"}) {
		t.Errorf("backlinks of ivo-petrenko %q", got)
	}
	if got := backlinks("people/ivo"); !reflect.DeepEqual(got, []string{"state"}) || cn.AllBacklinkCounts(nil)["people/ivo"] != 1 {
		t.Errorf("backlinks of people/ivo %q", got)
	}
	if got := backlinks("golf"); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("backlinks of golf %q", got)
	}
}

func pageText(t *testing.T, cn *Pages, slug string) string {
	t.Helper()
	if store.OpenerInUse() != nil {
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
