// Page moves: a page or a folder of pages to a new place, with the links
// to them re-pointed and the commits they need (MovePage, MoveFolder).

package pages

import (
	"context"
	"path/filepath"
	"slices"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// MovePage moves a page's file, points the links to it at the new slug
// (wherever every reader sees where it went), in one landing of user's
// with message: the page, the copies of the uploads it takes along, the
// pages and task files beside it whose links user writes
// (MoveWithLinks); the others are landed right after, as Zonewiki's,
// a landing per place, and not when the move's own commit failed
// (landTheirs). Once the move may be made, first is done (the text
// the page held uncommitted kept, another user's draft too), then the
// other users' drafts of the pages and task files whose links it
// re-points are committed, and of no other: a refused move commits
// nothing (othersFirst). across: the words of its parts where its old
// name and its new lie in different stores (MoveWithLinks; nil: refused
// across stores). yes: the digest of the question the door put
// (checkReaders), which MoveWithLinks puts again of what it writes.
func (pg *Pages) MovePage(ph shared.PagesHeld, user access.Asker, oldPath, newPath, slug, newSlug, message string, first func() error, across *movedAcross, yes string) ([]string, error) {
	if err := pg.CheckHeld(ph, "MovePage"); err != nil {
		return nil, err
	}
	moves := map[string]string{slug: newSlug}
	changed, linkErr, err := pg.MoveWithLinks(ph, user, [][2]string{{oldPath, newPath}}, moves, map[string]string{newSlug: newPath}, message, newSlug, yes, first, across)
	if err != nil && !pagefiles.WrittenAnyway(err) {
		return nil, err
	}
	pg.WatchesMoved(user, moves, "", "", false)
	if err != nil {
		return changed, err
	}
	return changed, linkErr
}

// othersFirst: what an operation that writes many pages does once it may
// be made (FileWrites.First): first (nil: nothing), what the pages it
// replaces held uncommitted kept (keepPending), then the other users'
// drafts of the rest committed (CommitOthersDrafts), those in what it
// writes alone (in: writtenBy). first comes first so
// that it commits another user's draft of such a page too and says so
// (kept): committed by CommitOthersDrafts, it would find nothing left.
func (pg *Pages) othersFirst(ph shared.PagesHeld, user access.Asker, first func() error, in func(rel string) bool) func() error {
	return func() error {
		if first != nil {
			if err := first(); err != nil {
				return err
			}
		}
		return pg.CommitOthersDrafts(ph, user, in)
	}
}

// writtenBy: whether a file (its path from the wiki's folder, as git names
// it) is one of files (absolute paths), those an operation writes: the
// pages it moves or appends to, and the pages and task files whose links
// it re-points (LinksInto). What others left uncommitted anywhere else,
// in a place it writes in too, isn't the operation's to commit
// (othersFirst).
func (pg *Pages) writtenBy(files []string) func(rel string) bool {
	return func(rel string) bool {
		return slices.Contains(files, filepath.Join(pg.Cfg.Data, filepath.FromSlash(rel)))
	}
}

// MoveFolder moves every page in a folder (and its subfolders) to
// newFolder, as MovePage does for one, all in one landing of user's (the
// links elsewhere than where the pages went, or user doesn't write,
// re-pointed in Zonewiki's right after, a landing per place: landTheirs): returns the
// (slug, new slug) moves, A–Z, and the files whose links changed
// (MoveWithLinks).
// The caller checks that no target exists (and the landing expects each
// new name absent). Other files in the folder (images…) stay; the
// folders the move left empty go (the store's landing). Nothing moves where the listing
// of the folder's pages skipped one it couldn't read (folderPages). first, then the other users'
// drafts, across and yes, as for MovePage.
func (pg *Pages) moveFolder(ph shared.PagesHeld, user access.Asker, folder, newFolder, message, yes string, first func() error, across *movedAcross) ([][2]string, []string, error) {
	if err := pg.CheckHeld(ph, "moveFolder"); err != nil {
		return nil, nil, err
	}
	var moves, pairs [][2]string
	moved, paths := map[string]string{}, map[string]string{}
	pages, err := pg.folderPages(context.Background(), folder)
	switch {
	case storage.OnlySkipped(err):
		return nil, nil, pg.folderUnread(folder, err)
	case err != nil:
		return nil, nil, err
	}
	for _, p := range pages {
		newSlug := newFolder + p.Slug[len(folder):]
		newPath := filepath.Join(pg.Cfg.Data, filepath.FromSlash(newSlug+".md"))
		moves = append(moves, [2]string{p.Slug, newSlug})
		pairs = append(pairs, [2]string{p.Path, newPath})
		moved[p.Slug], paths[newSlug] = newSlug, newPath
	}
	// Nothing moved when one can't be, as the refusals promise.
	changed, linkErr, err := pg.MoveWithLinks(ph, user, pairs, moved, paths, message, newFolder+"/", yes, first, across)
	if err != nil && !pagefiles.WrittenAnyway(err) {
		return nil, nil, err
	}
	pg.WatchesMoved(user, moved, folder, newFolder, false)
	if err != nil {
		return moves, changed, err
	}
	return moves, changed, linkErr
}

// MoveFolderSaid: MoveFolder of folder to newFolder (first as there)
// whose landing says moved; where the two lie in different stores it
// lands as a sequence, the part that gains the pages saying moved and
// the one that takes them away away, each of which names only its own
// store's names (a space's end: SpacePagesMovedIn, SpacePagesMovedOut).
func (pg *Pages) MoveFolderSaid(ph shared.PagesHeld, user access.Asker, folder, newFolder, moved, away, yes string, first func() error) ([][2]string, []string, error) {
	if err := pg.CheckHeld(ph, "MoveFolderSaid"); err != nil {
		return nil, nil, err
	}
	return pg.moveFolder(ph, user, folder, newFolder, moved, yes, first, pg.movedAcrossSaid(folder, newFolder, away, moved))
}

// folderPages: the pages in folder and below, A–Z, each with its file, as
// the store lists them (Pages.Names under folder), and the listing's
// error: a storage.Skipped where it went past an entry it couldn't read
// (the pages, all it could read), any other where it failed (none). What
// decides on the whole of a folder (its move) refuses on either: it can't
// go past a page it couldn't read, which would be left behind.
func (pg *Pages) folderPages(ctx context.Context, folder string) ([]pagefiles.PageFile, error) {
	var out []pagefiles.PageFile
	err := pg.PageStore().Names(ctx, storage.Under(folder), func(slug string) bool {
		out = append(out, pg.PageFile(slug))
		return true
	})
	if err != nil && !storage.OnlySkipped(err) {
		return nil, err
	}
	return pagefiles.SortPages(out), err
}
