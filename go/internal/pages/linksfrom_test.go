package pages

import (
	"context"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
)

// LinksFrom: the From of the wiki's layout as it is now (SpaceStores on
// a repository per space), from which a page's links resolve inside its
// space; every door asks it here.
func TestLinksFromIsTheWikisLayout(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/notes/x": "# X\n"})
	f := cn.LinksFrom("main/notes/x")
	if rel, ok := place.ResolveLink(f, "Idea", func(string) bool { return false }); !ok || rel != "main/idea" {
		t.Errorf("[[Idea]] from main/notes/x: %q, %v; want main/idea", rel, ok)
	}
	if rel, _, ok := place.ResolveHref(f, "../y.md"); !ok || rel != "main/y" {
		t.Errorf("../y.md from main/notes/x: %q, %v; want main/y", rel, ok)
	}
}

// A cached entry resolved under another layout is stale, whatever its
// stamp: its targets are read again under the wiki's (MetaAt).
func TestPageMetaOfAnotherLayoutIsReadAgain(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/a": "# A\n\n[[B]]\n", "main/b": "# B\n"})
	ctx := context.Background()
	pi, err := cn.PageStore().Stat(ctx, "main/a")
	if err != nil {
		t.Fatal(err)
	}
	cn.MetaCache["main/a"] = pagefiles.PageMetaEntry{At: pi.At, Layout: place.OneStore, Title: "Old",
		Targets: map[string]bool{"b": true}}
	if e := cn.MetaAt(ctx, "main/a", pi.At); e.Title != "A" || !e.Targets["main/b"] || e.Layout != place.SpaceStores {
		t.Errorf("entry %q, targets %v, layout %v; want A, main/b, SpaceStores", e.Title, e.Targets, e.Layout)
	}
	if e := cn.MetaAt(ctx, "main/a", pi.At); e.Title != "A" {
		t.Errorf("the entry read again isn't kept: %q", e.Title)
	}
}
