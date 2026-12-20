package access

// OneStorePlaceOf, the old layout's reading free of an Access (for the
// format, internal/reformat), reads every rel as PlaceOf does under
// OneStore, but for the wiki's guide, which it reads as the main space's.

import (
	"testing"
	"zonewiki/internal/place"
)

func TestOneStorePlaceSameAsPlaceOf(t *testing.T) {
	ac := testAccess(t, nil)
	withUsers(t, ac, "alice", "bob")
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	writeSpace(t, ac, "dev", "members = alice:owns\n")
	guide := 0
	for _, rel := range []string{
		"x", "notes/a", "wiki-guide", "AGENTS.md", "CLAUDE.md", "private/alice/x", "groups/dev/x", "_tasks/open.json",
		"spaces", "spaces/x", "Spaces/dev/x", "spaces/Dev/x", "spaces/ops/x", "spaces/main/x", "spaces/x_y/z", "ſpaces/dev/x",
		"spaces/~/alice/x", "spaces/~/Alice/x", "spaces/~/alice/journal/x", "spaces/~/alice/Journal/x", "spaces/~/alice/ſcrap/x",
		"spaces/~/bob/journal/x", "spaces/~/ghost/x", "spaces/~/alice", "spaces/~/bob/../alice/journal/x", "spaces/dev/../x",
	} {
		want := ac.PlaceOf(rel)
		if want.Kind == place.OfGuide {
			want, guide = place.Everyone(), guide+1
		}
		if got := OneStorePlaceOf(ac.Settings(), rel); got != want {
			t.Errorf("%s: OneStorePlaceOf %+v, PlaceOf %+v", rel, got, want)
		}
	}
	if guide != 3 {
		t.Errorf("%d of the rels read as the wiki's guide, want 3", guide)
	}
	if got := OneStorePlaceOf(nil, "x"); got.Kind != place.OfNoOne {
		t.Errorf("no settings: %+v, want no one's", got)
	}
}
