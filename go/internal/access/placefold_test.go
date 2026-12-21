package access

// A space's and a user's folder name (B6.8f): PlaceOf reads a folder as a
// name's only where it is spelled so, and then the scan of the stores'
// folders, by which a new space's name is taken (spacePlaceOnDisk), lists
// it: a space made on a name that isn't taken never reads pages already
// lying there, in another case or a look-alike's folder neither.

import (
	"slices"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// placeFoldFolders: folder names in other cases and look-alikes: the
// dotted capital I (U+0130), which strings.ToLower makes an i but
// EqualFold doesn't take for one; the Kelvin sign (U+212A) and the long s,
// which EqualFold takes for k and s; the dotless i, which neither does.
var placeFoldFolders = []string{"lift", "LIFT", "lİft", "lıft", "Kiln", "ſhed", "SHED"}

// placeFoldNames: the names asked of each folder.
var placeFoldNames = []string{"lift", "kiln", "shed"}

func TestPlaceOfReadsAFolderAsTheNameTakenCountsIt(t *testing.T) {
	accessOnDiskOnly(t, "a folder of a name no space may have")
	t.Parallel()
	for _, f := range placeFoldFolders {
		ac := testAccess(t, nil)
		putTestFile(t, ac, f+"/p.md", "# P\n")
		putTestFile(t, ac, "~/"+f+"/home/p.md", "# P\n")
		found, err := ac.StoreFoldersOnDisk() // before there is a space or a user of the name
		mustDo(t, err)
		withGroups(t, ac, nil, "lift:lift", "kiln:kiln", "shed:shed")
		space, user := ac.PlaceOf(f+"/p"), ac.PlaceOf("~/"+f+"/home/p")
		for _, n := range placeFoldNames {
			for folder, read := range map[string]bool{
				place.SpaceStores.SpaceFolder(n): space == SpacePlace(n),
				place.SpaceStores.UserFolder(n):  user == place.Place{Kind: place.OfUser, Name: n},
			} {
				listed := slices.ContainsFunc(found, func(on store.StoreFolderOnDisk) bool { return on.Key == folder })
				if read != (f == n) || listed != read {
					t.Errorf("the folder %s read as %s: %v, listed as it on disk %v", f, folder, read, listed)
				}
			}
		}
	}
}
