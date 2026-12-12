// Page moves: a page or a folder of pages to a new place, with the links
// to them re-pointed and the commits they need (movePage, MoveFolder).

package content

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// movePage moves a page's file, points the links to it at the new slug
// (wherever every reader sees where it went: moveWithLinks), and commits
// the move (by user) with the copies of the uploads it takes along, the pages and tasks files whose links changed
// beside the page where it went that user writes; the others are
// committed right after, as Zonewiki's, a commit per place, and not when
// the move's own commit failed (repointedApart, commitRepointed). Once the move may be made, first is done (the text
// the page held uncommitted kept, another user's draft too), then the
// other users' drafts of the pages and task files whose links it
// re-points are committed, and of no other: a refused move commits
// nothing (othersFirst).
func (cn *Content) movePage(user access.Asker, oldPath, newPath, slug, newSlug, message string, first func() error) ([]string, error) {
	moves := map[string]string{slug: newSlug}
	changed, taken, linkErr, err := cn.MoveWithLinks(user, [][2]string{{oldPath, newPath}}, moves, map[string]string{newSlug: newPath}, first)
	if err != nil {
		return nil, err
	}
	cn.WatchesMoved(user, moves, "", "", false)
	files := append([]string{oldPath, newPath}, taken...)
	mine, theirs := cn.repointedApart(user, cn.placesOf(newSlug), nil, changed)
	if _, err := cn.Land(store.Landing{User: user.Name, Message: message, Paths: append(files, mine...)}); err != nil {
		return changed, pagefiles.NotCommitted(err)
	}
	return changed, moreLinksLeft(linkErr, cn.commitRepointed(user, newSlug, theirs))
}

// othersFirst: what an operation that writes many pages does once it may
// be made (FileWrites.First): first (nil: nothing), what the pages it
// replaces held uncommitted kept (keepPending), then the other users'
// drafts of the rest committed (CommitOthersDrafts), those in what it
// writes alone (in: writtenBy). first comes first so
// that it commits another user's draft of such a page too and says so
// (kept): committed by CommitOthersDrafts, it would find nothing left.
func (cn *Content) othersFirst(user access.Asker, first func() error, in func(rel string) bool) func() error {
	return func() error {
		if first != nil {
			if err := first(); err != nil {
				return err
			}
		}
		return cn.CommitOthersDrafts(user, in)
	}
}

// writtenBy: whether a file (its path from the wiki's folder, as git names
// it) is one of files (absolute paths), those an operation writes: the
// pages it moves or appends to, and the pages and task files whose links
// it re-points (linksInto). What others left uncommitted anywhere else,
// in a place it writes in too, isn't the operation's to commit
// (othersFirst).
func (cn *Content) writtenBy(files []string) func(rel string) bool {
	return func(rel string) bool {
		return slices.Contains(files, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
	}
}

// MoveFolder moves every page in a folder (and its subfolders) to
// newFolder, as movePage does for one, all in one commit of user's (the
// links elsewhere than where the pages went, or user doesn't write,
// re-pointed in Zonewiki's right after: repointedApart, commitRepointed): returns the (slug, new slug) moves, A–Z, and the
// files whose links changed (moveWithLinks).
// The caller checks that no target exists. Other files in the folder
// (images…) stay; folders left empty go. Nothing moves where the listing
// of the folder's pages skipped one it couldn't read (folderPages). first, then the other users'
// drafts, as for movePage.
func (cn *Content) MoveFolder(user access.Asker, folder, newFolder, message string, first func() error) ([][2]string, []string, error) {
	var moves, pairs [][2]string
	var touched []string
	moved, paths := map[string]string{}, map[string]string{}
	pages, err := cn.folderPages(context.Background(), folder)
	switch {
	case storage.OnlySkipped(err):
		return nil, nil, cn.folderUnread(folder, err)
	case err != nil:
		return nil, nil, err
	}
	for _, p := range pages {
		newSlug := newFolder + p.Slug[len(folder):]
		newPath := filepath.Join(cn.Cfg.Data, filepath.FromSlash(newSlug+".md"))
		moves = append(moves, [2]string{p.Slug, newSlug})
		pairs = append(pairs, [2]string{p.Path, newPath})
		moved[p.Slug], paths[newSlug] = newSlug, newPath
		touched = append(touched, p.Path, newPath)
	}
	// Nothing moved when one can't be, as the refusals promise.
	changed, taken, linkErr, err := cn.MoveWithLinks(user, pairs, moved, paths, first)
	if err != nil {
		return nil, nil, err
	}
	cn.WatchesMoved(user, moved, folder, newFolder, false)
	touched = append(touched, taken...)
	var dirs []string
	_ = filepath.WalkDir(filepath.Join(cn.Cfg.Data, filepath.FromSlash(folder)), func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			dirs = append(dirs, p)
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- { // the deepest first
		_ = os.Remove(dirs[i]) // fails when not empty
	}
	commit := append([]string{}, touched...)
	var still []string
	for _, p := range changed {
		if pagefiles.Exists(p) {
			still = append(still, p)
		}
	}
	var to []place.Place
	for _, m := range moves {
		to = append(to, cn.placesOf(m[1])...)
	}
	mine, theirs := cn.repointedApart(user, to, nil, changed)
	for _, p := range mine {
		if !slices.Contains(touched, p) {
			commit = append(commit, p)
		}
	}
	if _, err := cn.Land(store.Landing{User: user.Name, Message: message, Paths: commit}); err != nil {
		return moves, still, pagefiles.NotCommitted(err)
	}
	return moves, still, moreLinksLeft(linkErr, cn.commitRepointed(user, newFolder+"/", theirs))
}

// folderPages: the pages in folder and below, A–Z, each with its file, as
// the store lists them (Pages.Names under folder), and the listing's
// error: a storage.Skipped where it went past an entry it couldn't read
// (the pages, all it could read), any other where it failed (none). What
// decides on the whole of a folder (its move) refuses on either: it can't
// go past a page it couldn't read, which would be left behind.
func (cn *Content) folderPages(ctx context.Context, folder string) ([]pagefiles.PageFile, error) {
	var out []pagefiles.PageFile
	err := cn.PageStore().Names(ctx, storage.Under(folder), func(slug string) bool {
		out = append(out, cn.pageFile(slug))
		return true
	})
	if err != nil && !storage.OnlySkipped(err) {
		return nil, err
	}
	return pagefiles.SortPages(out), err
}
