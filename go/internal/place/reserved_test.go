package place_test

// The names the new layout keeps for itself (ReservedSpaceNames,
// ReservedPrivateSpaceNames, design-6c settled 12): a space may have one
// today, so the format must refuse it until renamed, and the new layout
// gives such a space no store of its own.

import (
	"slices"
	"testing"

	"zonewiki/internal/place"
)

func TestPlaceReservedSpaceNames(t *testing.T) {
	if want := []string{"spaces", "groups", "home"}; !slices.Equal(place.ReservedSpaceNames, want) {
		t.Errorf("ReservedSpaceNames %q, want %q", place.ReservedSpaceNames, want)
	}
	for _, name := range place.ReservedSpaceNames {
		if !place.SpaceName(name) || slices.Contains(place.NoSpaceNames, name) {
			t.Errorf("%s: a made space may not have it today (SpaceName), so it needs no reserving", name)
		}
	}
	if _, _, ok := place.StoreOf("spaces/x.md"); ok {
		t.Error("spaces/x.md is in a store in a store per space: a space spaces would have one")
	}
	for _, name := range place.ReservedPrivateSpaceNames {
		if !place.PrivateSpaceName(name) {
			t.Errorf("%s: a private space may not have it today (PrivateSpaceName)", name)
		}
		if _, ok := place.PrivateSpaceFolder("alice", name); ok {
			t.Errorf("private space %s has a folder of its own in a store per space", name)
		}
	}
}
