// Page moves: a page or a folder of pages to a new place, with the links
// to them re-pointed and the commits they need (MovePage, MoveFolder).

package pages

import (
	"context"
	"errors"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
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
func (pg *Pages) MovePage(ph shared.PagesHeld, user access.Asker, oldPath, newPath, slug, newSlug string, message commitwords.Subject, first func() error, across *movedAcross, yes string) ([]string, error) {
	if err := pg.CheckHeld(ph, "MovePage"); err != nil {
		return nil, err
	}
	moves := map[string]string{slug: newSlug}
	changed, linkErr, err := pg.MoveWithLinks(ph, user, [][2]string{{oldPath, newPath}}, moves, map[string]string{newSlug: newPath}, message, newSlug, yes, first, across)
	if err != nil && !pagefiles.WrittenAnyway(err) {
		return nil, err
	}
	pg.WatchesMoved(user, pg.namesMoved(moves, err), "", "", false)
	if err != nil {
		return changed, besideLinksLeft(err, linkErr)
	}
	return changed, linkErr
}

// namesMoved: moves as WatchesMoved is told them, their landing having
// answered err: as they are where it is made without an error; else each
// page is looked at, and one still at its old name, or of which that can't
// be told, stays there (slug to itself). Where a part of it isn't
// committed (storage.ErrNotCommitted), whether the rest is in place or
// not, one at its new name too has moved: its old copy waits for the next
// start or its mover (not of one taken back in part, storage.ErrTakeBack).
func (pg *Pages) namesMoved(moves map[string]string, err error) map[string]string {
	if err == nil {
		return moves
	}
	uncommitted := errors.Is(err, storage.ErrNotCommitted) && !errors.Is(err, storage.ErrTakeBack)
	look := func(slug string) (bool, error) { return storage.Exists(context.Background(), pg.PageStore(), slug) }
	names := maps.Clone(moves)
	for slug, to := range moves {
		if there, err := look(to); uncommitted && there && err == nil {
			continue
		}
		if there, err := look(slug); there || err != nil {
			names[slug] = slug
		}
	}
	return names
}

// othersFirst: what an operation that writes many pages does once it may
// be made (FileWrites.First): every part asked first what is uncommitted
// (pendingFirst), so that one that can't say refuses the operation before
// first commits anything; then first (nil: nothing), what the pages it
// replaces held uncommitted kept (keepPending), then the other users'
// drafts of the rest committed (CommitOthersDrafts), those in what it
// writes alone (absolute paths): own, the files of its own landing, and
// links, the other pages and task files whose links it re-points
// (LinksInto), of which those in the parts unasked then names aren't to be
// written (theirLinks); such a part isn't asked again after first. What
// others left uncommitted anywhere else, in a place it writes in too, isn't
// the operation's to commit. first comes first so that it commits another
// user's draft of such a page too and says so (kept): committed by
// CommitOthersDrafts, it would find nothing left.
func (pg *Pages) othersFirst(ph shared.PagesHeld, user access.Asker, first func() error, own, links []string, unasked *[]string) func() error {
	return func() error {
		if first != nil {
			_, left, err := pg.pendingFirst(ph, user, own, links)
			if err != nil {
				return err
			}
			if err := first(); err != nil {
				return err
			}
			*unasked = left
			links = slices.DeleteFunc(slices.Clone(links), func(p string) bool {
				part, ok := pg.PartOf(p)
				return ok && slices.Contains(left, part)
			})
		}
		more, err := pg.CommitOthersDrafts(ph, user, own, links)
		*unasked = append(*unasked, more...)
		return err
	}
}

// MoveFolder moves every page in a folder (and its subfolders; but a
// private space's untouched home, movingPages) to newFolder, as MovePage does for one, all in one landing of user's (the
// links elsewhere than where the pages went, or user doesn't write,
// re-pointed in Zonewiki's right after, a landing per place: landTheirs): returns the
// (slug, new slug) moves, A–Z, and the files whose links changed
// (MoveWithLinks).
// The caller checks that no target exists (and the landing expects each
// new name absent). Other files in the folder (images…) stay; the
// folders the move left empty go (the store's landing). Nothing moves where the listing
// of the folder's pages skipped one it couldn't read (folderPages). first, then the other users'
// drafts, across and yes, as for MovePage.
func (pg *Pages) moveFolder(ph shared.PagesHeld, user access.Asker, folder, newFolder string, message commitwords.Subject, yes string, first func() error, across *movedAcross) ([][2]string, []string, error) {
	if err := pg.CheckHeld(ph, "moveFolder"); err != nil {
		return nil, nil, err
	}
	var moves, pairs [][2]string
	moved, paths := map[string]string{}, map[string]string{}
	pages, err := pg.movingPages(context.Background(), user, folder)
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
	pg.WatchesMoved(user, pg.namesMoved(moved, err), folder, newFolder, false)
	if err != nil {
		return moves, changed, besideLinksLeft(err, linkErr)
	}
	return moves, changed, linkErr
}

// movingPages: the pages a move of folder by user takes along, for its
// check and for the move alike: every one in it (folderPages, its error
// too), but of user's own private space (OwnPrivateTop) the home as
// Zonewiki wrote it, which says that they alone see it, and stays with the
// space. Refused where that home is the only page, and where it couldn't
// be read, so whether it stays can't be told.
func (pg *Pages) movingPages(ctx context.Context, user access.Asker, folder string) ([]pagefiles.PageFile, error) {
	pages, err := pg.folderPages(ctx, folder)
	if err != nil || !pg.OwnPrivateTop(user, folder) {
		return pages, err
	}
	home := place.IndexOf(folder)
	at := slices.IndexFunc(pages, func(p pagefiles.PageFile) bool { return p.Slug == home })
	if at < 0 {
		return pages, nil
	}
	text, err := pg.ReadPage(ctx, home)
	switch {
	case err != nil:
		return nil, pg.folderUnread(folder, err)
	case !untouchedPrivateHome(text):
		return pages, nil
	case len(pages) == 1:
		return nil, refusal.Refuse(msgFolderOnlyHome, pg.PrivateSpaceTitle(user, path.Base(folder)))
	}
	return slices.Delete(pages, at, at+1), nil
}

// untouchedPrivateHome: text is a private space's home as Zonewiki wrote
// it, under the title it names itself: the space's may have changed since,
// which leaves its home as it was.
func untouchedPrivateHome(text string) bool {
	title, _, _ := strings.Cut(strings.TrimPrefix(text, "# "), "\n")
	return text == access.PrivateSpaceHomeText(title)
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
