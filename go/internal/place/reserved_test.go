package place_test

// The names the layout keeps for itself (ReservedSpaceNames; home, a
// user's personal space): no store of its own for a space of such a name.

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
	if _, ok := place.PrivateSpaceFolder("alice", "home"); ok {
		t.Error("a private space home has a folder of its own, a user's personal space's")
	}
}
