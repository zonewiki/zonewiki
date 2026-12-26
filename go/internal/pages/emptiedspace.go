// What a move of all of a private space's pages tells its user of the
// space they left (the web's folder view and MCP's rename_page both say it,
// to that user alone: the pages' new readers aren't told where they came from).
package pages

import (
	"context"
	"slices"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
)

// EmptiedSpace: after user's move of folder (MoveFolderOp, its moves):
// "space" where folder is their own private space's, still there without
// its pages, "home" where its home, untouched, stayed in it too (or
// whether it did can't be told); "" for any other folder.
func (pg *Pages) EmptiedSpace(user access.Asker, folder string, moves [][2]string) string {
	folder = entryName(folder)
	if !pg.OwnPrivateTop(user, folder) {
		return ""
	}
	home := place.IndexOf(folder)
	if slices.ContainsFunc(moves, func(m [2]string) bool { return m[0] == home }) {
		return "space"
	}
	if there, err := pg.PageInStore(context.Background(), home); err == nil && !there {
		return "space"
	}
	return "home"
}

// EmptiedSpaceSaid: what EmptiedSpace's answer tells the space's user; ""
// for any other word.
// Open to the doors as a pure function of the answer's word.
//
//zone:door
func EmptiedSpaceSaid(kind string) string {
	switch kind {
	case "space":
		return msgSpaceEmptied.With().String()
	case "home":
		return msgSpaceEmptiedHome.With().String()
	}
	return ""
}
