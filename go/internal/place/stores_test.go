package place_test

import (
	"testing"
	"zonewiki/internal/mdtext"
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

// A typed name's rel under each layout: under OneStore its slug
// (mdtext.ToSlug, unchanged); under SpaceStores the space's key as
// written (StoreOf) and the rest slugged, the whole slugged where its
// names are no space's (design-6b, Facts), and "" (refused) for a name
// led by "~" that is no private space's.
func TestSlugCutsTheSpaceKeyFirst(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"Tickets/BUG 1234", "spaces/~/Alice/Notes", "spaces/~Alice", "~/alice/home/My Page", "Main/X", ""} {
		if got, want := place.OneStore.Slug(name), mdtext.ToSlug(name); got != want {
			t.Errorf("OneStore.Slug(%q) = %q, want ToSlug's %q", name, got, want)
		}
	}
	for name, want := range map[string]string{
		"~/alice/home/My Page":  "~/alice/home/my-page",
		"~/alice/journal/A/B c": "~/alice/journal/a/b-c",
		"~/alice/home/../x":     "~/alice/home/x",
		"main/Tickets/BUG 1234": "main/tickets/bug-1234",
		"dev/x y":               "dev/x-y",
		"Dev/X":                 "dev/x",
		"~/Alice/home/x":        "",
		" ~/alice/home/x ":      "~/alice/home/x",
		"~/alice/home /x":       "",
		"~/zed":                 "",
		"~":                     "",
		"~alice/journal/x":      "",
		"~Alice/home/x":         "",
		" Dev/X":                "dev/x",
		"~/alice/home":          "~/alice/home",
		"dev/":                  "dev",
		"~/alice/home/..":       "~/alice/home",
		"Tickets/BUG 1234":      "tickets/bug-1234",
		"spaces/~/alice/home/x": "spaces/~/alice/home/x",
	} {
		if got := place.SpaceStores.Slug(name); got != want {
			t.Errorf("SpaceStores.Slug(%q) = %q, want %q", name, got, want)
		}
	}
}

// Where a note moved into the wiki goes under each layout: under
// OneStore mdtext.PromotedSlug's answer, unchanged; under SpaceStores the
// folder's space key as written, the rest slugged.
func TestPromotedSlugCutsTheSpaceKeyFirst(t *testing.T) {
	t.Parallel()
	for _, c := range [][3]string{{"Folder X", "My/Note", "2026-01-02"}, {"spaces/~/Alice/Notes", "n", ""}, {"", "n", ""}, {"a", "", ""}} {
		if got, want := place.OneStore.PromotedSlug(c[0], c[1], c[2]), mdtext.PromotedSlug(c[0], c[1], c[2]); got != want {
			t.Errorf("OneStore.PromotedSlug(%q) = %q, want mdtext's %q", c, got, want)
		}
	}
	for _, c := range [][4]string{
		{"~/alice/home", "My Note", "", "~/alice/home/my-note"},
		{"~/alice/journal/Sub F", "My/Note", "2026-01-02", "~/alice/journal/sub-f/2026-01-02_my-note"},
		{"dev", "N", "", "dev/n"},
		{"", "N", "", "n"},
		{"~/alice/home", "", "", ""},
		{"~/Alice/home", "N", "", ""},
	} {
		if got := place.SpaceStores.PromotedSlug(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("SpaceStores.PromotedSlug(%q, %q, %q) = %q, want %q", c[0], c[1], c[2], got, c[3])
		}
	}
}
