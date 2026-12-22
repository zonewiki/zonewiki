// What Make private does to the folder of the made space it leaves
// (docs/spec/spaces.md): its pages deleted with what no page shows
// (deletePlaceFolder), the pending ones kept in git first; whether a folder
// holds anything is asked, and it is removed, by placefolders.go. This file uses nothing groups.go declares
// (TestAPlacesFolderNeedsNoGroupsPage).

package spaces

import (
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
)

// deletePlaceFolder deletes the pages of a place's folder (paths:
// FolderHolds) and what else is in it but its task folder, its uploads too,
// in one commit with the message given: the half Make private leaves. What
// it deletes stays in git, as its caller asked (makePrivateUnkept). Returns
// why nothing was deleted (err), or that it was but isn't committed
// (uncommitted).
func (sps *Spaces) deletePlaceFolder(ph shared.PagesHeld, user access.Asker, folder string, paths []string, message string) (uncommitted, err error) {
	if _, err := sps.KeepPendingPages(ph, paths, folder+"/"); err != nil {
		return nil, err
	}
	if err := sps.RemovePlaceFolder(user, folder, message, false); err != nil {
		if !pagefiles.WrittenAnyway(err) {
			return nil, err
		}
		uncommitted = err
	}
	return uncommitted, nil
}

// spaceSaid: the space name as a commit of its end says it: as its
// store's key is spelled where the wiki keeps a store a space
// (place.SpaceStores: a private space's "~alice/journal" is
// "~/alice/journal", which the store-words rule reads as its own store,
// where "alice/journal" would be another's), else as named.
func (sps *Spaces) spaceSaid(name string) string {
	if l := sps.Layout(); l == place.SpaceStores {
		if key, ok := l.AddressedFolder(name); ok {
			return key
		}
	}
	return name
}
