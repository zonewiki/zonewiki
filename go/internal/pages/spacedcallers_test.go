package pages

import (
	"testing"
	"zonewiki/internal/place"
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
