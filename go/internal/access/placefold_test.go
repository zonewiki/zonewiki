package access

// One case fold for a space's and a user's folder name (B6.8f): PlaceOf
// reads a folder as a name's exactly where the store's Taken counts the
// folder as that name (EqualFold), so a space or user made on a name that
// isn't taken never reads pages already lying there.

import (
	"testing"
	"zonewiki/internal/place"
)

// placeFoldFolders: folder names in other cases and look-alikes: the
// dotted capital I (U+0130), which strings.ToLower makes an i but
// EqualFold doesn't take for one; the Kelvin sign (U+212A) and the long s,
// which EqualFold takes for k and s; the dotless i, which neither does.
var placeFoldFolders = []string{"lift", "LIFT", "lİft", "lıft", "Kiln", "ſhed", "SHED"}

// placeFoldNames: the names asked of each folder.
var placeFoldNames = []string{"lift", "kiln", "shed"}

func TestPlaceOfReadsAFolderAsTheNameTakenCountsIt(t *testing.T) {
	t.Parallel()
	for _, f := range placeFoldFolders {
		ac := testAccess(t, map[string]string{"spaces/" + f + "/p": "# P\n", "spaces/~/" + f + "/p": "# P\n"})
		withUsers(t, ac, placeFoldNames...)
		space, user := ac.PlaceOf("spaces/"+f+"/p"), ac.PlaceOf("spaces/~/"+f+"/p")
		for _, n := range placeFoldNames {
			if read, taken := space == SpacePlace(n), ac.FolderLies(place.OneStore.SpaceFolder(n)); read != taken {
				t.Errorf("spaces/%s/p: read as space %s's %v (%+v), name taken %v", f, n, read, space, taken)
			}
			if read, taken := user == (place.Place{Kind: place.OfUser, Name: n}), ac.FolderLies(place.OneStore.UserFolder(n)); read != taken {
				t.Errorf("spaces/~/%s/p: read as user %s's %v (%+v), name taken %v", f, n, read, user, taken)
			}
		}
	}
}

// A private space's home is in its folder as PlaceOf folds the folder's
// name: spaces/~/alice/ſcrap/ is the folder of alice's space scrap.
func TestAPrivateSpacesHomeIsInItsFolderAsPlaceOfFoldsIt(t *testing.T) {
	ac := testAccess(t, map[string]string{"spaces/~/alice/ſcrap/day": "# Day\n"})
	withUsers(t, ac, "alice")
	writeSpace(t, ac, "~alice/scrap", "title = Scrap\n")
	if got := ac.PrivateSpaceHome(AsUser("alice"), "scrap"); got != "spaces/~/alice/ſcrap/index" {
		t.Errorf("home %q, want spaces/~/alice/ſcrap/index", got)
	}
}
