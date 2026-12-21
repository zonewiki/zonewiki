package access

// OneStorePlaceOf, the old layout's reading free of an Access, by which
// zonewiki format (internal/reformat) tells whose each file of a format-3
// wiki is.

import (
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
)

// Each rel of a wiki in the old layout is whose it was there: cleaned,
// spaces/ and the folders' names in it folded in any case (EqualFold), a
// private space's by its file, what no space or user has no one's; the
// wiki's guide the main space's.
func TestOneStorePlaceSameAsPlaceOf(t *testing.T) {
	ac := testAccess(t, nil)
	withUsers(t, ac, "alice", "bob")
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	writeSpace(t, ac, "dev", "members = alice:owns\n")
	everyone, noOne := place.Everyone(), place.Place{Kind: place.OfNoOne}
	dev, alice := SpacePlace("dev"), place.Place{Kind: place.OfUser, Name: "alice"}
	journal := place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	for rel, want := range map[string]place.Place{
		"x": everyone, "notes/a": everyone, "wiki-guide": everyone, "AGENTS.md": everyone, "CLAUDE.md": everyone,
		"private/alice/x": everyone, "groups/dev/x": everyone, "_tasks/open.json": everyone,
		"spaces": noOne, "spaces/x": noOne, "spaces/main/x": noOne, "spaces/x_y/z": noOne, "spaces/dev/../x": noOne,
		"Spaces/dev/x": dev, "spaces/Dev/x": dev, "ſpaces/dev/x": dev, "spaces/ops/x": SpacePlace("ops"),
		"spaces/~/alice/x": alice, "spaces/~/Alice/x": alice, "spaces/~/alice/ſcrap/x": alice,
		"spaces/~/alice/journal/x": journal, "spaces/~/alice/Journal/x": journal, "spaces/~/bob/../alice/journal/x": journal,
		"spaces/~/bob/journal/x": {Kind: place.OfUser, Name: "bob"},
		"spaces/~/ghost/x":       noOne, "spaces/~/alice": noOne,
	} {
		if got := OneStorePlaceOf(ac.Settings(), rel); got != want {
			t.Errorf("%s: %+v, want %+v", rel, got, want)
		}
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
