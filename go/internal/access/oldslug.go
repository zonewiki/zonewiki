// An address from before the wiki had a repository per space (format 3),
// led to where the page went: the redirect table says the new name
// (Store.MovedTo), and here it is asked whether this asker may be told.
// Every no is alike, and for a place they don't see nothing is asked of
// the store, so neither an answer nor its cost tells them that a page is
// there.

package access

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// OldSlug: the slug the page of the old layout's slug has now, where user
// sees its place (NameFor), the page is there and hidden, the request's
// own rule (sharing mode's), says no of it. For a door whose own lookup of
// slug found nothing: a page at the old address wins. An error is a no,
// said in the log.
func (ac *Access) OldSlug(user Asker, slug string, hidden func(slug string) bool) (string, bool) {
	to, ok := ac.MovedTo(slug)
	if !ok || !ac.oldNameKept(slug, to, ac.NameFor(user, to)) {
		return "", false
	}
	_, err := ac.wikiPages().Stat(context.Background(), to)
	if err != nil {
		if !errors.Is(err, storage.ErrNotExist) {
			oplog.Logf("the old address %s leads nowhere, as %s can't be read: %v", slug, to, err)
		}
		return "", false
	}
	if hidden(to) {
		return "", false
	}
	return to, true
}

// OldFolder: OldSlug for a folder's address, a space's own folder too
// (spaces/dev) and the top ("", the main space's): the folder's name now,
// where a page is in it or below that hidden, the whole of what user
// doesn't find there (Pages.HiddenPage), doesn't leave out.
func (ac *Access) OldFolder(user Asker, folder string, hidden func(slug string) bool) (string, bool) {
	to, ok := ac.MovedTo(path.Join(folder, "page")) // as FolderNameFor asks: the table has rules for what is in a folder
	to = strings.TrimSuffix(to, "/page")
	if !ok || !ac.oldNameKept(folder, to, ac.FolderNameFor(user, to)) {
		return "", false
	}
	pages, err := ac.SeenPagesStrict(user, to)
	if err != nil {
		oplog.Logf("the old address %s leads nowhere, as the pages in %s can't be listed: %v", folder, to, err)
		return "", false
	}
	found := func(p pagefiles.PageFile) bool {
		return strings.HasPrefix(p.Slug, to+"/") && !hidden(p.Slug)
	}
	if !slices.ContainsFunc(pages, found) {
		return "", false
	}
	return to, true
}

// oldNameKept: named, what NameFor says of to, is NameKept; where the store
// couldn't be asked, which only who sees the place is told, a line in the
// log.
func (ac *Access) oldNameKept(old, to string, named Naming) bool {
	if named == NameUnjudged {
		oplog.Logf("the old address %s leads nowhere, as the store couldn't be asked of %s", old, to)
	}
	return named == NameKept
}
