package pages

import (
	"context"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
)

// LinksFrom: the From of the wiki's layout as it is now (OneStore in a
// wiki kept whole), from which a page's links resolve as before; every
// door asks it here.
func TestLinksFromIsTheWikisLayout(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"notes/x": "# X\n"})
	f := cn.LinksFrom("notes/x")
	if rel, ok := place.ResolveLink(f, "Idea", func(string) bool { return false }); !ok || rel != "idea" {
		t.Errorf("[[Idea]] from notes/x: %q, %v; want idea", rel, ok)
	}
	if rel, _, ok := place.ResolveHref(f, "../y.md"); !ok || rel != "y" {
		t.Errorf("../y.md from notes/x: %q, %v; want y", rel, ok)
	}
}

// A cached entry resolved under another layout is stale, whatever its
// stamp: its targets are read again under the wiki's (MetaAt).
func TestPageMetaOfAnotherLayoutIsReadAgain(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"a": "# A\n\n[[B]]\n", "b": "# B\n"})
	ctx := context.Background()
	pi, err := cn.PageStore().Stat(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	cn.MetaCache["a"] = pagefiles.PageMetaEntry{At: pi.At, Layout: place.SpaceStores, Title: "Old",
		Targets: map[string]bool{"main/b": true}}
	if e := cn.MetaAt(ctx, "a", pi.At); e.Title != "A" || !e.Targets["b"] || e.Layout != place.OneStore {
		t.Errorf("entry %q, targets %v, layout %v; want A, b, OneStore", e.Title, e.Targets, e.Layout)
	}
	if e := cn.MetaAt(ctx, "a", pi.At); e.Title != "A" {
		t.Errorf("the entry read again isn't kept: %q", e.Title)
	}
}
