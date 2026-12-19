package place_test

import (
	"testing"
	"zonewiki/internal/place"
)

// The store of a wiki rel under each layout (design-router 1.3): under
// OneStore every rel is the store ""'s as it is; under SpaceStores a
// space's folder is its store's, and what lies at the top, in spaces/,
// in a user's folder outside a space, or in a folder no space can be
// called is no one's.
func TestStoreOfReadsASpaceFromARelsNames(t *testing.T) {
	t.Parallel()
	type at struct {
		key, inner string
		ok         bool
	}
	none := at{}
	for _, c := range []struct {
		rel    string
		spaces at
	}{
		{"recipes/soup.md", at{"recipes", "soup.md", true}},
		{"main/recipes/soup.md", at{"main", "recipes/soup.md", true}},
		{"spaces/dev/idea.md", none},
		{"dev/idea.md", at{"dev", "idea.md", true}},
		{"dev/notes/deep/idea.md", at{"dev", "notes/deep/idea.md", true}},
		{"~/alice/home/x.md", at{"~/alice/home", "x.md", true}},
		{"~/alice/journal/x.md", at{"~/alice/journal", "x.md", true}},
		{"~/alice/journal/a/b.md", at{"~/alice/journal", "a/b.md", true}},
		{"~/alice/x.md", none},
		{"~/x.md", none},
		{"x.md", none},
		{"_tasks/open.json", none},
		{"_assets/logo.png", none},
		{"dev", none},
		{"~/alice/home", none},
		{"Dev/idea.md", none},
		{"~/Alice/home/x.md", none},
		{"~/alice/_assets/x.png", none},
		{"private/x.md", none},
		{"shared/x.md", none},
	} {
		if key, inner, ok := place.StoreOf(place.OneStore, c.rel); key != "" || inner != c.rel || !ok {
			t.Errorf("OneStore %q: %q, %q, %v; want the store \"\", the rel as it is", c.rel, key, inner, ok)
		}
		if key, inner, ok := place.StoreOf(place.SpaceStores, c.rel); (at{key, inner, ok}) != c.spaces {
			t.Errorf("SpaceStores %q: %q, %q, %v; want %+v", c.rel, key, inner, ok, c.spaces)
		}
	}
	if key, inner, ok := place.StoreOf(place.StoreLayout(99), "dev/a.md"); (at{key, inner, ok}) != none {
		t.Errorf("an unknown layout: %q, %q, %v; want no one's", key, inner, ok)
	}
	for _, key := range []string{"", "dev", "~/alice/home"} {
		if got := place.StoreFolder(key); got != key {
			t.Errorf("StoreFolder(%q): %q", key, got)
		}
	}
}
