// A folder's listing (docs/spec/navigation.md, The folder view): the
// pages in a folder the request finds, and its subfolders with how many
// of those each holds, read from the page list the search modal reads.

package pages

import (
	"context"
	"errors"
	"path"
	"sort"
	"strings"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
)

// ListFolder: the folder's pages that rq finds (HiddenPage: sharing mode
// too) and that are in the space whose folder holds it, so the main
// space's top leaves spaces/ out and spaces/ itself is none; its index
// first, the others by title or as ask says. Subfolders come from those
// pages alone, so no folder's name or count comes from a page hidden from
// rq. ok false where rq finds nothing there: a folder that isn't, or
// whose every page is hidden, alike.
func (pg *Pages) ListFolder(rq *shared.Req, folder string, ask pagefiles.FolderAsk) (pagefiles.FolderList, bool) {
	out := pagefiles.FolderList{Folder: folder}
	prefix := folder + "/"
	if folder == "" {
		prefix = ""
	}
	space, l := pg.PlaceOf(prefix+"x"), pg.Layout()
	counts := map[string]int{}
	for _, p := range rq.PageFiles(pg.Shared) {
		rest, in := strings.CutPrefix(p.Slug, prefix)
		if !in || !l.Lists(space, pg.PlaceOf(p.Slug)) || pg.HiddenPage(rq, p.Slug) {
			continue
		}
		sub, _, deeper := strings.Cut(rest, "/")
		if deeper {
			counts[sub]++
			if !ask.Deep {
				continue
			}
		}
		if page, ok := pg.folderPage(rq.Context(), p); ok {
			out.Pages = append(out.Pages, page)
		}
	}
	for name, n := range counts {
		out.Folders = append(out.Folders, pagefiles.Subfolder{Name: name, Path: prefix + name, Pages: n})
	}
	sort.Slice(out.Folders, func(i, j int) bool { return out.Folders[i].Name < out.Folders[j].Name })
	pagefiles.SortFolderPages(out.Pages, place.IndexOf(folder), ask.ByEdit)
	return out, len(out.Pages)+len(out.Folders) > 0
}

// FoundFolder: the deepest of the folder dir and the folders it is in
// where rq finds a page, as ListFolder finds it (of that folder's space,
// HiddenPage not); ok false for none. It walks those folders alone, not
// the wiki's page list (a new page's editor asks it), up to the first page
// found. dir "" is the wiki's top: a page of the main space found anywhere,
// its folder walked without spaces/ (WalkMainPages), where none is.
func (pg *Pages) FoundFolder(rq *shared.Req, dir string) (found string, ok bool) {
	l := pg.Layout()
	for f := dir; f != "."; f = path.Dir(f) {
		space := pg.PlaceOf(path.Join(f, "x"))
		find := func(p pagefiles.PageFile) bool {
			ok = l.Lists(space, pg.PlaceOf(p.Slug)) && !pg.HiddenPage(rq, p.Slug)
			return !ok
		}
		if f == "" {
			pg.WalkMainPages(find)
			return f, ok
		}
		if pg.WalkPages(f, find, nil); ok {
			return f, ok
		}
	}
	return "", false
}

// folderPage: p as a folder lists it, by one Stat of the store: its time
// and the stamp its meta entry is asked by (MetaAt); ok false for a page
// gone meanwhile, or one whose stamp can't be read.
func (pg *Pages) folderPage(ctx context.Context, p pagefiles.PageFile) (pagefiles.FolderPage, bool) {
	pi, err := pg.PageStore().Stat(ctx, p.Slug)
	if err != nil {
		return pagefiles.FolderPage{}, false
	}
	e := pg.MetaAt(ctx, p.Slug, pi.At)
	return pagefiles.FolderPage{Slug: p.Slug, Title: e.Title, Summary: pg.folderSummary(ctx, p.Slug, e), Edited: pi.Modified}, true
}

// folderSummary: e's summary, worked out from the page slug's text when e
// has none yet and kept in the cache's entry, as long as that is still e
// (the same stamp) and the text read is of that stamp: a summary of older
// text never goes on a newer entry, nor a newer one on an older. A page
// that can't be read gives none, kept nowhere.
func (pg *Pages) folderSummary(ctx context.Context, slug string, e pagefiles.PageMetaEntry) string {
	if e.Summarized {
		return e.Summary
	}
	text, at, err := pg.PageStore().Read(ctx, slug)
	if err != nil {
		return ""
	}
	summary := strings.Clone(pagefiles.PageSummary(strings.ToValidUTF8(text, "�")))
	if e.At.IsZero() || at != e.At {
		return summary
	}
	pg.MetaMu.Lock()
	defer pg.MetaMu.Unlock()
	if cached, ok := pg.MetaCache[slug]; ok && cached.At == e.At {
		cached.Summary, cached.Summarized = summary, true
		pg.MetaCache[slug] = cached
	}
	return summary
}

// UserFoldersHeld: the users' folders (UserFolder) that hold a page or a
// file somewhere below, by their rels, as the store has them (Folders: a
// folder holding nothing is none); an error where it couldn't list them,
// never "none held".
func (pg *Pages) UserFoldersHeld(ctx context.Context) (map[string]bool, error) {
	l := pg.Layout()
	users, named := l.PrivateSpaceFolder("u", "x") // spaces/~/u/x, ~/u/x: the users' folders' parent is two up
	if !named {
		return nil, errors.New("this layout keeps no users' folders")
	}
	folders, err := pg.PageStore().Folders(ctx, path.Dir(path.Dir(users)))
	if err != nil {
		return nil, err
	}
	held := make(map[string]bool, len(folders))
	for _, f := range folders {
		held[l.UserFolder(path.Base(f))] = true // under SpaceStores ~/alice holds for ~/alice/home, as spaces/~/alice its private spaces
	}
	return held, nil
}
