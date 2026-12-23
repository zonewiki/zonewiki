package access

import (
	"testing"
	"zonewiki/internal/place"
)

// A place with no folder in a store per space (a private space named home,
// whose folder would be the personal space's; no slug or owner reads
// as one, PlaceOf and OwnerPlace give no one's) is said without one,
// never "in /".
func TestSeenByFolderSaysNoneWhereTheLayoutHasNone(t *testing.T) {
	ac := placeSpacedAccess(t)
	home := place.Place{Kind: place.OfUser, Name: "alice", Space: "home"}
	if said := ac.folderSaid(home, ", in "); said != "" {
		t.Errorf("a place with no folder: %q", said)
	}
	if said := ac.folderSaid(place.Place{Kind: place.OfSpace, Name: "dev"}, ", in "); said != ", in dev/" {
		t.Errorf("dev: %q", said)
	}
}
