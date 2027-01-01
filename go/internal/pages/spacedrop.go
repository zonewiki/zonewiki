// What the pages keep of a space beside its folder, dropped when the space
// is deleted for good (the spaces' DropSpacePlaces): the drafts left in
// conflicts, the changes proposed to its guides, and what the process keeps
// of the histories and pages.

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
	return pg.dropSpaceFolders(pg.LeftDraftsDir(), key, "drafts")
}

// DropSpaceProposals: DropSpaceDrafts for the changes that users' assistants
// proposed to the guides of the space key (ProposeGuideOp), each of which
// holds a guide's whole text. Under the page lock (ph).
func (pg *Pages) DropSpaceProposals(ph shared.PagesHeld, key storage.StoreKey) error {
	if err := pg.CheckHeld(ph, "DropSpaceProposals"); err != nil {
		return err
	}
	return pg.dropSpaceFolders(pg.guideProposalsDir(), key, "proposals")
}

// dropSpaceFolders: the space key's folder deleted in every user's folder in
// dir, one in .zone/ with a folder a user (DropSpaceDrafts); what: what it
// holds, for the errors.
func (pg *Pages) dropSpaceFolders(dir string, key storage.StoreKey, what string) error {
	users, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("the %s users left can't be listed: %w", what, err)
	}
	var errs []error
	var changed []string // the unchanged too: a run before may have failed at the sync
	for _, u := range users {
		changed = append(changed, filepath.Join(dir, u.Name(), filepath.FromSlash(string(key))))
		if err := dropDraftsIn(filepath.Join(dir, u.Name()), strings.Split(string(key), "/")); err != nil {
			errs = append(errs, fmt.Errorf("the %s %s left in the space can't be deleted: %w", what, u.Name(), atomicfile.WithoutPath(err))) // the path may name a page
		}
	}
	if err := atomicfile.SyncDirs(pg.Cfg.Data, changed...); err != nil {
		errs = append(errs, fmt.Errorf("the users' folders of %s can't be synced: %w", what, atomicfile.WithoutPath(err)))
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
	return pg.dropUserFolder(pg.LeftDraftsDir(), user, "drafts")
}

// DropUserProposals: DropUserDrafts for the changes of guides the
// user's assistants proposed (ProposeGuideOp), so that no later user of
// the name is taken for who proposed them: as the user is removed, when none
// can be confirmed any more, and with their home. had: some were there.
// Under the page lock (ph).
func (pg *Pages) DropUserProposals(ph shared.PagesHeld, user string) (had bool, err error) {
	if err := pg.CheckHeld(ph, "DropUserProposals"); err != nil {
		return false, err
	}
	if folderUser(user) {
		pages, _ := pg.proposedPages(user) // where that can't be told, the deletion says so
		had = len(pages) > 0
	}
	return had, pg.dropUserFolder(pg.guideProposalsDir(), user, "proposals")
}

// folderUser: user can have a folder of their name in .zone/ (their drafts,
// their proposals): one name, no step to another folder, no hidden one.
func folderUser(user string) bool {
	return user != "" && user == filepath.Base(user) && !strings.HasPrefix(user, ".")
}

// dropUserFolder: user's folder in dir, one in .zone/ with a folder a user,
// deleted with all in it (DropUserDrafts); what: what it holds, for the
// error.
func (pg *Pages) dropUserFolder(dir, user, what string) error {
	if !folderUser(user) {
		return fmt.Errorf("%q has no folder of %s: that is no user's name", user, what)
	}
	folder := filepath.Join(dir, user)
	err := os.RemoveAll(folder)
	if err == nil {
		err = atomicfile.SyncDirs(pg.Cfg.Data, folder)
	}
	if err != nil {
		return fmt.Errorf("the %s %s left can't be deleted: %w", what, user, atomicfile.WithoutPath(err)) // the path may name a page
	}
	return nil
}

// dropDraftsIn: the folder names names, one in the other, in a user's
// folder of drafts or proposals deleted with all in it, and the folders around it that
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
	lc.Pages, lc.guides, lc.at, lc.first, lc.unread, lc.marks = nil, nil, nil, nil, nil, nil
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
