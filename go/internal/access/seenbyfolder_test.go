package access

import (
	"strings"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// PageSeenBy and ListSeenBy name a space's folder as the wiki's layout
// keeps it: spaces/dev/ and spaces/~/alice/ in one repository, dev/ and
// ~/alice/home/ with a repository per space (format 4), never the other's.
func TestSeenByFolderSaysTheLayoutsFolder(t *testing.T) {
	for _, spaced := range []bool{false, true} {
		ac, dev, own := spacesWiki(t), "spaces/dev", "spaces/~/alice"
		if spaced {
			ac, dev, own = placeSpacedAccess(t), "dev", "~/alice/home"
		} else {
			ac.SplitStores(place.OneStore, []storage.StoreKey{""})
		}
		for _, c := range []struct{ said, want string }{
			{ac.PageSeenBy(dev + "/x"), "its folder is " + dev + "/)"},
			{ac.PageSeenBy(own + "/x"), "(a private page, in " + own + "/)"},
			{ac.ListSeenBy(taskmodel.UserOwner("alice")), "(a private list, in " + own + "/)"},
		} {
			if !strings.Contains(c.said, c.want) {
				t.Errorf("spaced %v: %q, want %q in it", spaced, c.said, c.want)
			}
		}
	}
}

// A place with no folder under SpaceStores (a private space named home,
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
