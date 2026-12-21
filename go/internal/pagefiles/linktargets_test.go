package pagefiles

import (
	"maps"
	"slices"
	"testing"
	"zonewiki/internal/place"
)

// A page's targets under SpaceStores: a wikilink under each of its
// candidates, free of which pages are there (design-6b M2), a markdown
// link under the rel its href leads to in the page's space, a refused one
// under none. Under OneStore the slug alone, as before.
func TestPageLinkTargetsKeepEveryCandidate(t *testing.T) {
	t.Parallel()
	text := "[[Meeting Notes]] [[/main/Idea]] [[/nowhere]] [a](sub/b.md) [c](../../x.md) " +
		"[d](/page/main/d) [e](/page/x) `[[Code]]`"
	dev, _ := place.FromPage(place.SpaceStores, "dev/p")
	want := []string{"dev/Meeting Notes", "dev/meeting-notes", "dev/sub/b", "main/Idea", "main/d", "main/idea"}
	if got := slices.Sorted(maps.Keys(PageLinkTargets(text, dev, nil))); !slices.Equal(got, want) {
		t.Errorf("under SpaceStores: %q; want %q", got, want)
	}
	one, _ := place.FromPage(place.OneStore, "dev/p")
	want = []string{"dev/sub/b", "main/d", "main/idea", "meeting-notes", "nowhere", "x"}
	if got := slices.Sorted(maps.Keys(PageLinkTargets(text, one, nil))); !slices.Equal(got, want) {
		t.Errorf("under OneStore: %q; want %q", got, want)
	}
	if got := PageLinkTargets(text, place.From{}, nil); len(got) != 0 {
		t.Errorf("from the zero From: %v; want none", got)
	}
}
