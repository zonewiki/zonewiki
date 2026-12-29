// A folder's listing (docs/spec/navigation.md, The folder view): the
// pages in a folder the request finds, and its subfolders with how many
// of those each holds, read from the page list the search modal reads.

package pages

import (
	"context"
	"path"
	"slices"
	"sort"
	"strings"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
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
	space := pg.PlaceOf(prefix + "x")
	counts := map[string]int{}
	for _, p := range rq.PageFiles(pg.Shared) {
		rest, in := strings.CutPrefix(p.Slug, prefix)
		if !in || !space.Lists(pg.PlaceOf(p.Slug)) || pg.HiddenPage(rq, p.Slug) {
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

// FolderFound: rq finds a page in folder or below, as ListFolder does, asked
// by whatever opens a folder or makes a page in one. Where it finds none, the
// error of what may hide one: a file that may say the folder's place is
// theirs can't be read (PlacesTold, the same whichever folder is named), or
// the place, which they see, can't all be listed (SeenPagesStrict). In sharing
// mode never an error, which would tell of a folder it hides: such a folder
// is one that isn't there.
func (pg *Pages) FolderFound(rq *shared.Req, folder string) (bool, error) {
	space, user := pg.PlaceIn(folder), rq.Who()
	finds := func(files []pagefiles.PageFile) bool {
		return slices.ContainsFunc(files, func(p pagefiles.PageFile) bool {
			return strings.HasPrefix(p.Slug, folder+"/") && space.Lists(pg.PlaceOf(p.Slug)) && !pg.HiddenPage(rq, p.Slug)
		})
	}
	var seen bool
	var untold error
	pg.UnderOneSet(user, func(*people.Settings) { seen, untold = pg.Sees(space, user), pg.PlacesTold(user) })
	if seen {
		if finds(rq.PageFiles(pg.Shared)) {
			return true, nil
		}
		var files []pagefiles.PageFile
		if files, untold = pg.SeenPagesStrict(user, folder); finds(files) {
			return true, nil
		}
	}
	if rq.Sharing {
		return false, nil
	}
	return false, untold
}

// FoundFolder: the deepest of the folder dir and the folders it is in
// where rq finds a page, as ListFolder finds it (of that folder's space,
// HiddenPage not); ok false for none. It walks those folders alone, not
// the wiki's page list (a new page's editor asks it), up to the first page
// found. dir "" is the wiki's top: a page of the main space found anywhere,
// its folder alone walked (WalkMainPages), where none is.
func (pg *Pages) FoundFolder(rq *shared.Req, dir string) (found string, ok bool) {
	for f := dir; f != "."; f = path.Dir(f) {
		space := pg.PlaceIn(f)
		find := func(p pagefiles.PageFile) bool {
			ok = space.Lists(pg.PlaceOf(p.Slug)) && !pg.HiddenPage(rq, p.Slug)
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

// UserFoldersHeld: the users whose folder (PrivateStoresFolder) holds a page
// or a file somewhere below, as the store has them (Folders: a folder
// holding nothing is none), and those of whom that can't be told (unread:
// one of their spaces can't be read), which nobody else's folder is; an
// error where it can't be told of any, never "none held".
func (pg *Pages) UserFoldersHeld(ctx context.Context) (held, unread map[string]bool, err error) {
	parts, err := pg.EveryPart()
	if err != nil {
		return nil, nil, err
	}
	held, unread = map[string]bool{}, map[string]bool{}
	for user := range pg.Settings().Users {
		top, ok := place.PrivateStoresFolder(user)
		if !ok {
			continue
		}
		folders, err := pg.PageStore().Folders(ctx, top)
		for _, part := range parts {
			if err == nil && strings.HasPrefix(part, top+"/") { // a closed one: Folders of top leaves it out
				_, err = pg.PageStore().Folders(ctx, part)
			}
		}
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if err != nil {
			oplog.Logf("whether %s holds anything can't be told: %v", top, err)
			unread[user] = true
		} else if len(folders) > 0 {
			held[user] = true
		}
	}
	return held, unread, nil
}
