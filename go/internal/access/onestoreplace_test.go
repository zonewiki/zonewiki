package access

// OneStorePlaceOf, the old layout's reading free of an Access (for the
// format, internal/reformat), reads every rel as PlaceOf does under
// OneStore, but for the wiki's guide, which it reads as the main space's.

import (
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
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

// OneStoreTaskFolderOwner reads a task folder as the task store of a wiki
// in the old layout does: the top's the shared owner's, a made space's
// its space's, a private space's its user's space's; a folder no owner
// has, no one's.
func TestOneStoreTaskFolderOwnerReadsTheOldLayout(t *testing.T) {
	for folder, want := range map[string]Owner{
		"":                       taskmodel.SharedOwner(),
		"spaces/dev":             taskmodel.SpaceOwner("dev"),
		"spaces/~/alice/journal": taskmodel.PrivateSpaceOwner("alice", "journal"),
	} {
		if got, ok := OneStoreTaskFolderOwner(folder); !ok || got != want {
			t.Errorf("%q: %v %v, want %v", folder, got, ok, want)
		}
	}
	for _, folder := range []string{"spaces/~", "spaces", "notes/x", "main"} {
		if got, ok := OneStoreTaskFolderOwner(folder); ok {
			t.Errorf("%q: %v, want no owner", folder, got)
		}
	}
}
