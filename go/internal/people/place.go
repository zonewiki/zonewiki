// The places the space book answers for as the wiki's place.go asks
// (internal/access/place.go, PlaceOf): which of a user's private spaces a
// path lies in, and whether a private space's file is gone. What a place
// is, is package place's.

package people

import (
	"strings"

	"zonewiki/internal/place"
)

// PrivateIn: the private space of user that below (what lies in their
// folder, its case folded) is in: its first name where a folder is below
// it and the space book has a file of that name under that very user
// (PrivateSpace: one that can't be read is none), the name as the file's
// is written; "" for the personal space, as without the file. Never from
// the path alone, so a folder with no file is the personal space's, and a
// look-alike spelling ("journaſ") another folder's.
func (b *spaceBook) PrivateIn(user, below string) string {
	space, _, deeper := strings.Cut(below, "/")
	if !deeper || !b.PrivateSpace(user, space) {
		return ""
	}
	return space
}

// PrivateUnread: the private space of user that below (as PrivateIn has
// it) may be, where the space book can't say: its file is there and can't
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
// or keep and can't read (PrivateSpace): one removed, or never made, whose
// tasks no one sees (SeesTasksAt). The book only denies here, never grants.
func (s *Settings) SpaceGoneIn(p place.Place) bool {
	return p.Kind == place.OfUser && p.Space != "" && !s.spaces.PrivateSpace(p.Name, p.Space)
}
