package mcp

import (
	"maps"
	"reflect"
	"slices"
	"testing"
	"zonewiki/internal/place"
)

// linkMissesAsked6b2b: a sees and an isPage over the rels seen and pages
// given, and every question each was asked, in order.
func linkMissesAsked6b2b(seen, pages []string) (sees, isPage func(string) bool, asked *[]string) {
	asked = &[]string{}
	sees = func(rel string) bool {
		*asked = append(*asked, "sees "+rel)
		return slices.Contains(seen, rel)
	}
	isPage = func(rel string) bool {
		*asked = append(*asked, "page "+rel)
		if !slices.Contains(seen, rel) {
			panic("asked whether " + rel + " is a page before it was seen")
		}
		return slices.Contains(pages, rel)
	}
	return sees, isPage, asked
}

// Under SpaceStores (a From handed in) a link's rel is asked of sees
// before anything else: one the reader may not see is never reported and
// no page there is asked of. A wikilink is missing where no candidate is
// a page; one that names no space, an href above the space's top, is
// reported by its text with nothing asked.
func TestLinkMissesAskSeesFirst(t *testing.T) {
	t.Parallel()
	dev, _ := place.FromPage(place.SpaceStores, "dev/p")
	text := "[[Meeting Notes]] [[Gone]] [[/secret/Plan]] [[/nowhere]] [a](sub/b.md) [c](/page/secret/c) [d](../../x.md)"
	sees, isPage, asked := linkMissesAsked6b2b(
		[]string{"dev/Meeting Notes", "dev/meeting-notes", "dev/gone", "dev/sub/b"},
		[]string{"dev/Meeting Notes"})
	got := linkMisses(text, text, dev, sees, isPage)
	want := map[string]string{"[[Gone]]": "dev/gone", "[[/nowhere]]": "", "[a](sub/b.md)": "dev/sub/b", "[d](../../x.md)": ""}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("missing: %v; want %v", got, want)
	}
	for _, q := range *asked {
		if q == "page secret/Plan" || q == "page secret/plan" || q == "page secret/c" {
			t.Errorf("asked %q of a rel the reader may not see", q)
		}
	}
	if !slices.Contains(*asked, "sees secret/plan") || !slices.Contains(*asked, "sees secret/c") {
		t.Errorf("the hidden links' rels weren't asked of sees: %q", *asked)
	}
	if keys := slices.Sorted(maps.Keys(got)); slices.Contains(keys, "[[/secret/Plan]]") {
		t.Errorf("a link the reader may not see is reported: %q", keys)
	}
}

// check_links' suggestion is the guessed page written as a link from the
// page the broken link is on: inside its space bare, from another
// "/key/inner"; none for a link that resolves to none.
func TestLinkSuggestionWritesFromThePage(t *testing.T) {
	t.Parallel()
	all := []string{"dev/idea", "main/home"}
	byBase := map[string][]string{"idea": {"dev/idea"}, "home": {"main/home"}}
	dev, _ := place.FromPage(place.SpaceStores, "dev/p")
	main, _ := place.FromPage(place.SpaceStores, "main/p")
	one, _ := place.FromPage(place.OneStore, "dev/p")
	for _, c := range []struct {
		f         place.From
		rel, want string
	}{
		{dev, "dev/ideas/idea", " (maybe [[idea]]?)"},
		{main, "main/Idea", " (maybe [[/dev/idea]]?)"},
		{main, "", ""},
		{main, "main/zzzzzzzzzzzz", ""},
		{one, "old/Idea", " (maybe [[dev/idea]]?)"},
	} {
		if got := linkSuggestion(c.f, c.rel, all, byBase); got != c.want {
			t.Errorf("linkSuggestion(%+v, %q): %q; want %q", c.f, c.rel, got, c.want)
		}
	}
}
