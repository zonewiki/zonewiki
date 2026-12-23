package pages

import (
	"testing"
	"zonewiki/internal/place"
)

// LinksFrom: the From of the wiki's layout as it is now (a store per space on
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
