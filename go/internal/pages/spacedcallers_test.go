package pages

import (
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// R7f: the pages' folder questions under SpaceStores, the OneStore
// answers unchanged beside them.

func TestSpacedCallersGuideKind(t *testing.T) {
	for _, c := range []struct {
		l            place.StoreLayout
		folder, slug string
		want         int
	}{
		{place.OneStore, "", "wiki-guide", 1},
		{place.OneStore, "main", "main/wiki-guide", 0},
		{place.SpaceStores, "main", "main/wiki-guide", 1},
		{place.SpaceStores, "", "wiki-guide", 0}, // the top is no space's: no guide there
		{place.SpaceStores, "dev", "dev/wiki-guide", 0},
		{place.SpaceStores, "dev", "dev/AGENTS", 2},
	} {
		if got := guideKind(c.l, c.folder, c.slug); got != c.want {
			t.Errorf("guideKind(%v, %q, %q) = %d, want %d", c.l, c.folder, c.slug, got, c.want)
		}
	}
}

func TestSpacedCallersDeletedPageName(t *testing.T) {
	for _, c := range []struct {
		slug       string
		one, split bool
	}{
		{"spaces/~/alice/x", true, false},
		{"~/alice/home/x", false, true},
		{"main/x", true, true},
		{"main/~x", false, false},
	} {
		if got := deletedPageName(place.OneStore, c.slug); got != c.one {
			t.Errorf("OneStore: deletedPageName(%q) = %v, want %v", c.slug, got, c.one)
		}
		if got := deletedPageName(place.SpaceStores, c.slug); got != c.split {
			t.Errorf("SpaceStores: deletedPageName(%q) = %v, want %v", c.slug, got, c.split)
		}
	}
}

func TestSpacedCallersTakesUploads(t *testing.T) {
	dev, task := place.Place{Kind: place.OfSpace, Name: "dev"}, place.PlaceOfTask("t1")
	if !takesUploads(place.SpaceStores, place.Everyone(), dev) {
		t.Error("SpaceStores: a page from main to dev takes no uploads")
	}
	if takesUploads(place.SpaceStores, task, dev) || !takesUploads(place.OneStore, task, dev) {
		t.Error("a task's place keeps uploads under SpaceStores, or none under OneStore")
	}
}

// spacedCallersPages: a test wiki of pages (testPages), split on
// SpaceStores into the stores keys (each holding a page in pages).
// Skipped where the wiki is kept in another store (one store whole).
func spacedCallersPages(t *testing.T, pages map[string]string, keys ...storage.StoreKey) *Pages {
	t.Helper()
	if store.OpenerInUse() != nil {
		t.Skip("the wiki kept in another store")
	}
	pg := testPages(t, pages)
	pg.SplitStores(place.SpaceStores, keys)
	return pg
}

// The guides of the main space's folder are main/wiki-guide first, then
// its guide files, under SpaceStores; dev's are its own; the top, no
// space's, has no wiki's guide. Under OneStore the top's are unchanged.
func TestSpacedCallersGuidesIn(t *testing.T) {
	one := testPages(t, map[string]string{"wiki-guide": "# G\n", "AGENTS": "# A\n", "spaces/dev/AGENTS": "# D\n"})
	if got, err := one.GuidesIn(""); err != nil || !slices.Equal(got, []string{"wiki-guide", "AGENTS"}) {
		t.Errorf("OneStore: the top's guides %v, %v", got, err)
	}
	pg := spacedCallersPages(t, map[string]string{"main/wiki-guide": "# G\n", "main/AGENTS": "# A\n", "dev/AGENTS": "# D\n"}, "main", "dev")
	for _, c := range []struct {
		folder string
		want   []string
	}{
		{"main", []string{"main/wiki-guide", "main/AGENTS"}},
		{"dev", []string{"dev/AGENTS"}},
	} {
		if got, err := pg.GuidesIn(c.folder); err != nil || !slices.Equal(got, c.want) {
			t.Errorf("SpaceStores: %s's guides %v, %v; want %v", c.folder, got, err, c.want)
		}
	}
	if got, _ := pg.GuidesIn(""); slices.Contains(got, "wiki-guide") || slices.Contains(got, "main/wiki-guide") {
		t.Errorf("SpaceStores: the top's guides %v name the wiki's guide", got)
	}
}

// A link to a missing shared page on a page of dev makes it in dev's
// folder at its name in the main folder: "idea" in spaces/dev under
// OneStore, main/idea as dev/idea under SpaceStores.
func TestSpacedCallersLinkNewTarget(t *testing.T) {
	alice := access.AsUser("alice")
	one := spacesWiki(t)
	putFile(t, one, "spaces/dev/notes.md", []byte("# Notes\n"))
	if target, group, err := one.LinkNewTarget(alice, "spaces/dev/notes", "idea"); err != nil || target != "spaces/dev/idea" || group != "dev" {
		t.Errorf("OneStore: %q for %q, %v", target, group, err)
	}
	if store.OpenerInUse() != nil {
		t.Skip("the wiki kept in another store")
	}
	pg := spacesWiki(t)
	for _, rel := range []string{"main/x.md", "dev/notes.md", "~/alice/home/index.md"} {
		putFile(t, pg, rel, []byte("# Page\n"))
	}
	pg.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev", "~/alice/home"})
	if target, group, err := pg.LinkNewTarget(alice, "dev/notes", "main/idea"); err != nil || target != "dev/idea" || group != "dev" {
		t.Errorf("SpaceStores: %q for %q, %v", target, group, err)
	}
	if target, _, err := pg.LinkNewTarget(alice, "dev/notes", "idea"); err == nil {
		t.Errorf("SpaceStores: the top's idea, no one's, offered %q", target)
	}
}
