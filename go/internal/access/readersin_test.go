package access

// settingsPlaceOf, free of an Access.

import (
	"testing"

	"zonewiki/internal/place"
)

// settingsPlaceOf reads every rel as PlaceOf does in a store per space,
// but for the wiki's guide, which it reads as the main space's.
func TestSettingsPlaceSameAsPlaceOf(t *testing.T) {
	ac := placeSpacedAccess(t)
	guide := 0
	rels := append([]string{"main/x", "main/a/b.md", "main/wiki-guide", "main/AGENTS.md", "main/CLAUDE.md", "dev/x",
		"~/alice/home/x", "~/alice/journal/x", "~/bob/home/x"}, placeSpacedNoOnes...)
	for _, rel := range rels {
		want := ac.PlaceOf(rel)
		if want.Kind == place.OfGuide {
			want, guide = place.Everyone(), guide+1
		}
		if got, _ := settingsPlaceOf(ac.Settings(), rel); got != want {
			t.Errorf("%s: settingsPlaceOf %+v, PlaceOf %+v", rel, got, want)
		}
	}
	if guide != 3 {
		t.Errorf("%d of the rels read as the wiki's guide, want 3", guide)
	}
	if got, _ := settingsPlaceOf(nil, "main/x"); got.Kind != place.OfNoOne {
		t.Errorf("no settings: %+v, want no one's", got)
	}
}
