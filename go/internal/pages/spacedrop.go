// What the pages keep of a space beside its folder, dropped when the space
// is deleted for good (the spaces' DropSpacePlaces): the drafts left in
// conflicts, and what the process keeps of the histories and pages.

package pages

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// DropSpaceDrafts: the drafts every user, and an asker of no name ("_"),
// left of pages of the space key (LeaveDraft) deleted, those that don't
// parse too: a draft's place says whose page it is of. An error where a
// folder can't be read or deleted, or has a link on the way, which isn't
// followed; it names the user and no page. The other users' go all the
// same. Under the page lock (ph), as LeaveDraft is.
func (pg *Pages) DropSpaceDrafts(ph shared.PagesHeld, key storage.StoreKey) error {
	if err := pg.CheckHeld(ph, "DropSpaceDrafts"); err != nil {
		return err
	}
	users, err := os.ReadDir(pg.LeftDraftsDir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("the drafts users left can't be listed: %w", err)
	}
	var errs []error
	var changed []string // the unchanged too: a run before may have failed at the sync
	for _, u := range users {
		changed = append(changed, filepath.Join(pg.LeftDraftsDir(), u.Name(), filepath.FromSlash(string(key))))
		if err := dropDraftsIn(filepath.Join(pg.LeftDraftsDir(), u.Name()), strings.Split(string(key), "/")); err != nil {
			var pe *fs.PathError
			if errors.As(err, &pe) {
				err = pe.Err // the path may name a page
			}
			errs = append(errs, fmt.Errorf("the drafts %s left in the space can't be deleted: %w", u.Name(), err))
		}
	}
	if err := atomicfile.SyncDirs(pg.Cfg.Data, changed...); err != nil {
		var pe *fs.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		errs = append(errs, fmt.Errorf("the users' folders of drafts can't be synced: %w", err))
	}
	return errors.Join(errs...)
}

// DropUserDrafts: every draft user left (LeaveDraft) deleted with their
// folder, of whatever space's pages: a removed user's, whose home is deleted
// for good. That nobody living has the name is the caller's to know. None
// there is none; a link in the folder's place or in it goes, never what it
// leads to. An error, which names no page: some may be there still, after a
// crash of the host too. Under the page lock (ph), as LeaveDraft is.
func (pg *Pages) DropUserDrafts(ph shared.PagesHeld, user string) error {
	if err := pg.CheckHeld(ph, "DropUserDrafts"); err != nil {
		return err
	}
	if user == "" || user != filepath.Base(user) || strings.HasPrefix(user, ".") {
		return fmt.Errorf("%q has no folder of drafts: that is no user's name", user)
	}
	folder := filepath.Join(pg.LeftDraftsDir(), user)
	err := os.RemoveAll(folder)
	if err == nil {
		err = atomicfile.SyncDirs(pg.Cfg.Data, folder)
	}
	if err != nil {
		var pe *fs.PathError
		if errors.As(err, &pe) {
			err = pe.Err // the path may name a page
		}
		return fmt.Errorf("the drafts %s left can't be deleted: %w", user, err)
	}
	return nil
}

// dropDraftsIn: the folder names names, one in the other, in a user's
// folder of drafts deleted with all in it, and the folders around it that
// are empty then. Nothing where it isn't there.
func dropDraftsIn(user string, names []string) error {
	at := user
	for i := 0; ; i++ {
		switch fi, err := os.Lstat(at); {
		case errors.Is(err, fs.ErrNotExist):
			return nil
		case err != nil:
			return err
		case !fi.IsDir() && i == 0 && fi.Mode()&fs.ModeSymlink == 0:
			return nil // a stray file beside the users' folders
		case !fi.IsDir():
			return errors.New("a link or a file is in the place of their folder")
		}
		if i == len(names) {
			break
		}
		at = filepath.Join(at, names[i])
	}
	if err := os.RemoveAll(at); err != nil {
		return err
	}
	for range names[1:] {
		at = filepath.Dir(at)
		if os.Remove(at) != nil {
			break // another space's drafts are in it
		}
	}
	return nil
}

// ForgetSpaceKept: what the process keeps of the space key's pages
// forgotten: their titles, links and tags, who edits them, and, of the
// whole wiki, the deleted pages and the last changes, read anew when next
// asked for. The whole, since a store that keeps the wiki in one history
// (SQLite's) has the same newest version after a deletion, and nothing
// else would say that they changed. Takes each one's own lock.
func (pg *Pages) ForgetSpaceKept(key storage.StoreKey) {
	in := func(slug string) bool { return strings.HasPrefix(slug, string(key)+"/") }
	pg.deletions.Lock()
	pg.deletions.stores, pg.deletions.titles = nil, nil
	pg.deletions.Unlock()
	lc := &pg.LastCommits
	lc.moves.Lock() // no look at the histories is between two of its steps
	defer lc.moves.Unlock()
	lc.Lock()
	lc.Wiki, lc.done = "", nil // LastCommitsSoon starts over; a scan that runs is dropped
	lc.Pages, lc.at, lc.first, lc.unread, lc.marks = nil, nil, nil, nil, nil
	lc.Unlock()
	pg.MetaMu.Lock()
	maps.DeleteFunc(pg.MetaCache, func(slug string, _ pagefiles.PageMetaEntry) bool { return in(slug) })
	pg.MetaMu.Unlock()
	pg.noshareMu.Lock()
	maps.DeleteFunc(pg.NoshareCache, func(slug string, _ pagefiles.NoshareEntry) bool { return in(slug) })
	pg.noshareMu.Unlock()
	pg.editing.Lock()
	maps.DeleteFunc(pg.editing.by, func(slug string, _ map[string]editingSeen) bool { return in(slug) })
	pg.editing.Unlock()
}
