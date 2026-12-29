// The places the space book answers for as the wiki's place.go asks
// (internal/access/place.go, PlaceOf): which of a user's private spaces a
// path lies in, and whether a private space's file is gone. What a place
// is, is package place's.

package people

import (
	"maps"
	"slices"
	"strings"

	"zonewiki/internal/place"
)

// privateGoes: the deletion for good of user's private space name is
// certain (goes).
func (b *spaceBook) privateGoes(user, name string) bool {
	return b.goes(place.Place{Kind: place.OfUser, Name: user, Space: name})
}

// PrivateUnread: the private space of user that below (a folder's name
// under ~/) may be, where the space book can't say: its file is there and can't
// be read, or user's files, or the spaces' folder, can't be listed
// (unlisted); false where it is a space or its file isn't there (the
// personal space's folder).
func (b *spaceBook) PrivateUnread(user, below string) (string, bool) {
	space, _, deeper := strings.Cut(below, "/")
	if b == nil || !deeper {
		return "", false
	}
	if k := b.private[user][space]; b.unread.all || b.unread.users[user] || k != nil && k.Broken != "" {
		return space, true
	}
	return "", false
}

// SpaceGoneIn: p is a private space whose file the settings s don't keep,
// or keep closed or can't read (PrivateSpace): one removed, closed, or never
// made, whose tasks no one sees (SeesTasksAt); or a user's home whose
// deletion for good is certain (goes). The book only denies here, never grants.
func (s *Settings) SpaceGoneIn(p place.Place) bool {
	return p.Kind == place.OfUser && (s.spaces.goes(p) || p.Space != "" && !s.spaces.PrivateSpace(p.Name, p.Space))
}

// MadeUnread: the made spaces whose file is there and can't be read
// (Broken) or looked at, or is a link, A–Z: what each says isn't known. all
// where no space's file can be told: their folder can't be listed, or there is no book.
func (b *spaceBook) MadeUnread() (names []string, all bool) {
	if b == nil || b.unread.all {
		return nil, true
	}
	for name := range b.unread.spaces {
		if name != place.MainSpaceFile {
			names = append(names, name)
		}
	}
	for name, k := range b.kept {
		if k.Broken != "" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names, false
}

// SpaceFileUnseen: why the file of the made space name, or of the main space
// (its file's name), can't be read where it can't be looked at or is none (a
// link, a folder), so that the book keeps no space of it; "" otherwise.
func (b *spaceBook) SpaceFileUnseen(name string) string {
	if b == nil {
		return ""
	}
	return b.unread.spaces[name]
}

// LeavesOut: a place of user's may be missing from what the book says is
// theirs, as a file that would say so can't be read: the spaces' folder
// can't be listed, or there is no book; or, of the places reaches lets
// through, user's folder of private spaces' files can't be listed, or the
// file of one of those, of a made space or of the main space is Broken,
// can't be looked at or is a link. Not a place whose deletion for good is
// certain (goes), which is no one's whatever its file says.
func (b *spaceBook) LeavesOut(user string, reaches func(place.Place) bool) bool {
	made, all := b.MadeUnread()
	if all {
		return true
	}
	out := func(p place.Place) bool { return !b.goes(p) && reaches(p) }
	for _, name := range made {
		if out(place.Place{Kind: place.OfSpace, Name: name}) {
			return true
		}
	}
	if (b.unread.spaces[place.MainSpaceFile] != "" || b.main != nil && b.main.Broken != "") && out(place.Everyone()) {
		return true
	}
	for name, k := range b.private[user] {
		if k.Broken != "" && out(place.Place{Kind: place.OfUser, Name: user, Space: name}) {
			return true
		}
	}
	// Whether their home goes says nothing of the spaces beside it.
	return b.unread.users[user] && reaches(place.Place{Kind: place.OfUser, Name: user})
}

// PrivateFiles: the names of user's private spaces with a file, the closed
// ones and those whose file can't be read too, A–Z; unread where the
// user's files, or the spaces' folder, can't be listed, or there is no
// book: which there are isn't known then.
func (b *spaceBook) PrivateFiles(user string) (names []string, unread bool) {
	if b == nil || b.unread.all || b.unread.users[user] {
		return nil, true
	}
	return slices.Sorted(maps.Keys(b.private[user])), false
}

// Unreadable: the spaces' files and folders b keeps as there but couldn't
// read, relative to the wiki, A–Z: the spaces' folder itself where it
// can't be listed, a user's folder of private spaces' files that can't
// be (~<user>), and every file that can't be read as a space's (Broken,
// can't be looked at, a link: the main space's, a made space's, a private
// space's). What a reader
// that may not guess (the format) refuses, never reading such a space as
// none; none for no book.
func (b *spaceBook) Unreadable() []string {
	if b == nil {
		return nil
	}
	dir := StateDirName + "/" + SpaceFilesDir
	var out []string
	if b.unread.all {
		out = append(out, dir)
	}
	for user := range b.unread.users {
		out = append(out, dir+"/"+place.UserMark+user)
	}
	for name := range b.unread.spaces {
		out = append(out, SpaceFileName(name))
	}
	for _, k := range append(slices.Collect(maps.Values(b.kept)), b.main) {
		if k != nil && k.Broken != "" {
			out = append(out, SpaceFileName(k.Name))
		}
	}
	for user, kept := range b.private {
		for name, k := range kept {
			if k.Broken != "" {
				out = append(out, dir+"/"+place.UserMark+user+"/"+name)
			}
		}
	}
	slices.Sort(out)
	return out
}
