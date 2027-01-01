// What follows from who sees what: the pages and folders an asker sees, to
// list or to search (VisiblePages, SeenFolders, SeenScope, SeesIn), and the
// parts of the wiki that are listed each by itself (EveryPart). One page is
// asked in access.go (CanSee, CanFind). A listing that failed is an error
// here, never fewer folders.

package access

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// SeesIn: user sees pages that can be in the folder or below it: the
// folder is in a place they see, or it is the wiki's top, ~ or ~/<user>
// (holdsFolders), which are no one's place but hold theirs (their private
// place where it is there for them, a group's they are in). The folder as it was
// typed: cleaned and without regard to case here, as PlaceOf takes a page.
// For a folder's watch, which covers every page below it: whether it is
// one the asker has anything of (WatchedItems).
func (ac *Access) SeesIn(user Asker, folder string) bool {
	switch top := strings.ToLower(path.Clean(folder)); {
	case ac.Sees(ac.PlaceIn(folder), user):
		return true
	case ac.holdsFolders(top):
		return ac.givenPrivate(user) || len(ac.SpacePlaces(user)) > 0
	}
	return false
}

// VisiblePages: the pages user finds in a list (CanFind), as IterPages
// lists them, or PagesAround where a store can't be listed.
// Open to the doors: only the pages the asker finds.
//
//zone:door
func (ac *Access) VisiblePages(user Asker) []pagefiles.PageFile {
	var out []pagefiles.PageFile
	for _, p := range ac.PagesAround(user) {
		if ac.CanFind(user, p.Slug) {
			out = append(out, p)
		}
	}
	return out
}

// VisibleSlugs: the slugs of VisiblePages, as a set.
// Open to the doors: only the pages the asker finds, by name.
//
//zone:door
func (ac *Access) VisibleSlugs(user Asker) map[string]bool {
	out := map[string]bool{}
	for _, p := range ac.VisiblePages(user) {
		out[p.Slug] = true
	}
	return out
}

// SeenFolders: the folders whose pages user sees, for what opens the files
// itself rather than through VisiblePages (grep_wiki's git grep, which is
// told these and no other): the folders of the stores, or of the spaces a
// store keeping the wiki whole holds, whose place they see (seenStores).
// Slash-separated, relative to the wiki, as they are on disk: the store's
// folders that hold something (Pages.Folders). Zonewiki's own folders
// (_…, .…) are none of them, and the caller leaves them out below these
// too. Listed from what is there: a folder made since isn't searched,
// rather than searched unasked. A folder in a seen place's that couldn't
// be listed is the error, and none of them: what reads them refuses (the
// grep). Of a place they don't see none is looked at.
func (ac *Access) SeenFolders(user Asker) ([]string, error) {
	seen, err := ac.seenStores(user)
	if err != nil {
		return nil, err
	}
	for _, folder := range seen {
		if _, err := ac.wikiPages().Folders(context.Background(), folder); err != nil {
			return nil, err
		}
	}
	return seen, nil
}

// seenStores: SeenFolders' folders, none listed yet: the folder of each
// store the wiki is kept in (the store's table, Repositories) whose place
// user sees, by its key alone: no store is listed for it, so a store of a
// place they don't see, one that can't be listed too, is never looked at
// (a tag's rename isn't refused for it); a seen store that can't be listed
// is the error of what then lists it. The table's error where it refuses
// (before the start's scan, a scan that failed, a folder being taken),
// never no folders: the grep would answer no hits. A store that keeps the
// wiki whole (SQLite) has no such table: there they are the places the
// settings name (seenByName), so a damaged row of a place they don't see
// is never come to.
func (ac *Access) seenStores(user Asker) ([]string, error) {
	return ac.storesOf(user, func(p place.Place) bool { return ac.Sees(p, user) })
}

// storesOf: seenStores, of the places takes says: those user sees, and for
// PastFolders the main space for who reads its guide's past alone.
func (ac *Access) storesOf(user Asker, takes func(place.Place) bool) ([]string, error) {
	if ac.KeptWhole() {
		return ac.seenByName(user, takes)
	}
	parts, err := ac.EveryPart()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, folder := range parts {
		if takes(ac.PlaceIn(folder)) {
			out = append(out, folder)
		}
	}
	return out, nil
}

// EveryPart: the folders of the parts of the wiki that are listed each by
// itself (storage.Under) where a listing of the whole fails, so that one
// that can't be read takes nothing from the others; A–Z, in both stores
// the same. Each is one place's folder, which PlaceIn(part) says: whoever
// is told of a part is judged by it (Sees), and nobody sees one that is no
// one's now (a private space closed, or whose file can't be read). On git
// they are the stores' folders (StoreFolders: those made, and the closed
// ones, whose listing fails; one not made yet holds nothing and is no
// part); in a store that
// keeps the wiki whole (SQLite), whose folders can't be asked past a
// damaged row, the settings' (settingsParts). What lies in no part is no
// one's (a folder of no space's file, of no user). The error where they
// can't be told, never fewer parts: the table's where it refuses, the
// spaces' files or a user's private spaces' not listed. The parts may
// change while they are listed: who goes by all of them asks again after
// (PartPages).
func (ac *Access) EveryPart() ([]string, error) {
	if ac.KeptWhole() {
		return settingsParts(ac.Settings())
	}
	out, err := ac.StoreFolders()
	slices.Sort(out)
	return out, err
}

// settingsParts: EveryPart's folders as the settings s name them, a page
// there or not: the main space's, each made space's and each user's
// personal space's, and their private spaces' (PrivateFiles).
func settingsParts(s *people.Settings) ([]string, error) {
	unread, all := s.Spaces().MadeUnread()
	if all {
		return nil, errSpacesUnread
	}
	out := []string{place.MainFolder()}
	for _, name := range slices.Concat(s.Spaces().Names(), unread) {
		out = append(out, place.SpaceFolder(name))
	}
	for user := range s.Users {
		names, unread := s.Spaces().PrivateFiles(user)
		if unread {
			return nil, errSpacesUnread
		}
		for _, name := range append(names, "") { // "": the personal space
			if folder, ok := place.PrivateSpaceFolder(user, name); ok {
				out = append(out, folder)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// errSpacesUnread: why no place of a user can be told.
var errSpacesUnread = errors.New("the spaces' files couldn't be listed")

// placesUnread: the error where which places are user's can't be told: the
// spaces' files couldn't be listed, or those of user's private spaces
// (PrivateUnread), which are asked of who was given Private alone: a
// connection without it sees none of them, so they stop nothing for it.
func (ac *Access) placesUnread(user Asker) error {
	owner := user.Name
	if !ac.givenPrivate(user) {
		owner = "" // of no user: the spaces' folder alone
	}
	if _, unread := ac.Settings().Spaces().PrivateUnread(owner, "home/page"); unread {
		return errSpacesUnread
	}
	return nil
}

// SpacesUntold: some of user's spaces may be missing from any list of them,
// for a file that can't be read, and telling them so gives nothing away: the
// Spaces page says it. Of the spaces' folder and of the main space's file,
// which everyone knows of, all are told; of a user's private spaces' folder
// or file, whose path says whose they are, that user alone. Of a made
// space's file nobody is: who is in it isn't known, and that there is one
// is not everyone's to know (an admin has its row, EverySpace).
// Open to the doors: it names no space, and tells of no other user's.
//
//zone:door
func (ac *Access) SpacesUntold(user Asker) bool { return ac.leavesOut(user, notMade) }

// PlacesTold: the error where a place of user's may be missing from those
// they see (leavesOut): the spaces' files couldn't be listed, or the file
// of a space that may be theirs couldn't be read. For what must reach every
// place of theirs or none (Commit all, an export of tasks); a list shows
// what is left.
// Open to the doors: the error names no space, and is the same for who is in
// it and who isn't.
//
//zone:door
func (ac *Access) PlacesTold(user Asker) error {
	if ac.leavesOut(user, anyPlace) {
		return errPlaceLeftOut
	}
	return nil
}

// errPlaceLeftOut: PlacesTold's, which names no space.
var errPlaceLeftOut = errors.New("a space's file couldn't be read, so which spaces are the user's can't be told")

// seenByName: storesOf's folders as the settings name them, of the main
// space, the made spaces user sees and their own, whether a page is there
// or not. The error where the places can't be told (placesUnread):
// never only those the rest of the settings tell of.
func (ac *Access) seenByName(user Asker, takes func(place.Place) bool) ([]string, error) {
	if err := ac.placesUnread(user); err != nil {
		return nil, err
	}
	var out []string
	for _, p := range slices.Concat([]place.Place{place.Everyone()}, ac.SpacePlaces(user), ac.PrivatePlaces(user)) {
		if folder, ok := p.Folder(); ok && takes(ac.PlaceIn(folder)) { // as its pages are judged: no place of one who is no user
			out = append(out, folder)
		}
	}
	return out, nil
}

// SeenScope: the part of the wiki user sees, for what has the store
// read it as a whole (grep_wiki, a tag's rename): the folders of
// SeenFolders, each with all below it: each a store's or a space's, whose
// every page is in the one place asked, so none is left out. No folder:
// the zero Scope, which reads nothing. A listing that failed is the
// error, never fewer folders: what reads it refuses.
func (ac *Access) SeenScope(user Asker) (storage.Scope, error) {
	folders, err := ac.SeenFolders(user)
	if err != nil {
		return storage.Scope{}, err
	}
	return storage.Under(folders...), nil
}
