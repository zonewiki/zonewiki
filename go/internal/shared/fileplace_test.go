package shared

import (
	"testing"
	"zonewiki/internal/place"
)

// The file of a page is in the page's place, one named as the guide's
// with another .md the main space's: what is written of the guide lands
// in a commit of its own (RepointedApart).
func TestAPagesFileIsInItsPagesPlace(t *testing.T) {
	t.Parallel()
	sh := testShared(t, nil)
	guide := place.Place{Kind: place.OfGuide}
	for slug, want := range map[string]place.Place{"main/AGENTS": guide, "main/AGENTS.md": place.Everyone(), "main/x": place.Everyone()} {
		if got, isTasks := sh.PlaceOfFile(slug + ".md"); got != want || isTasks || got != sh.PlaceOf(slug) {
			t.Errorf("the file of the page %s is in %+v (of tasks: %v), want %+v", slug, got, isTasks, want)
		}
	}
}
