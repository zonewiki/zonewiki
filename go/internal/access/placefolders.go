// What is done to a place's folder (docs/spec/users.md, A space ended):
// what no page shows removed after its pages moved into another place's
// folder or deleted when the place ends (that move and that deletion are
// spaces' spacefolders.go's), whether they may move, and whether it has a
// history. A place's folder is one folder with a name and a history,
// whoever is in the place: the functions here take the folder as place.go
// gives it, and the words that say what is done from the caller, which
// knows what the place is. Who is in a group, who owns it, who may rename
// or end it and which names are taken are groups.go's; this file uses
// nothing groups.go declares (TestAPlacesFolderNeedsNoGroupsPage).

package access

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
)

// FolderHasHistory: git has a commit that touched something in one of the
// folders (a place's: SpaceFolder, UserFolder), in any case, as
// HistoryPlaceOf reads a path ("Spaces/Dev/x" is dev's), whatever is there
// now; false without git.
// A log git couldn't give (a timeout, a broken object) is no proof of no
// past: the folders have one then, unless git says it has no commit at
// all, as a repository just made has none, or there is no repository
// (HasCommit).
func (ac *Access) FolderHasHistory(folders ...string) bool {
	if !ac.Cfg.GitEnabled {
		return false
	}
	found, err := ac.HasCommit("", folders...)
	return found || err != nil
}

// FolderLies: one of the folders (as place.go gives them: SpaceFolder,
// UserFolder) lies in the wiki, in any case (the store's Taken: EqualFold,
// wider than git's ASCII: on disk more names are taken, never fewer),
// whatever is in it: for whether a name is taken. Where the store can't
// tell (a folder on the way it can't list, a name it holds none by), the
// name is taken.
func (ac *Access) FolderLies(folders ...string) bool {
	for _, f := range folders {
		if taken, err := ac.wikiPages().Taken(context.Background(), f); taken || err != nil {
			return true
		}
	}
	return false
}

// FolderMoveRefused: why the pages in the folder from can't move to to
// (where they would be the same path below it) for user, who moves a
// place's folder whole: one would land where SafePath opens no page (a
// link on the way), or would become a guide there that wasn't one where it
// was (a page a guide pulls in: only who writes the guide writes those,
// GuideRefused, as the assistants that read the guide follow them). A place's folder
// moves with its pages whoever wrote them (a group renamed or ended, by
// who manages it), so where they come from isn't asked, but where they
// land is, as a move asks it (checkTarget). Pages the store can't list
// all of (folderPages) can't be asked: the move is refused.
func (ac *Access) FolderMoveRefused(user Asker, from, to string) error {
	pages, err := ac.folderPages(from)
	if err != nil {
		oplog.Logf("the pages of %s couldn't be listed: %v", from, err)
		return refusal.Refuse(msgPlaceFolderUnlisted, from)
	}
	for _, p := range pages {
		rest, _ := strings.CutPrefix(p.Slug, from+"/")
		n := to + "/" + rest
		switch {
		case ac.SafePath(n) == "":
			return refusal.Refuse(msgPlaceFolderCantBePage, n)
		case ac.GuideRefused(user, n) && !ac.GuideRefused(user, p.Slug):
			return refusal.RefuseAs(refusal.RefusedReadOnly, msgPlaceFolderWouldBeGuide, n)
		}
	}
	return nil
}

// FolderHolds: the files of the pages in the folder from (and below it),
// A–Z by slug, and whether it holds anything at all but its task folder
// (_tasks/) and its uploads (_assets/), which stay with the place
// (RemovePlaceFolder): pages, other files; a part of it that can't be read
// holds something, so it is never taken for empty, as does an _assets or
// _tasks that is no real folder (a file, a link), and a page the index
// holds. Pages the store can't list all of (folderPages) are none in
// paths, and the folder holds something. others: what else the folder
// holds that RemovePlaceFolder takes, by paths in the wiki: every file
// that is no page listed in paths (in a folder the listing never enters,
// _x or .x, too), and a part that can't be read, but a link (removed
// alone, what it leads to kept).
func (ac *Access) FolderHolds(from string) (paths []string, holds bool, others []string) {
	dir := filepath.Join(ac.Cfg.Data, from)
	pages, err := ac.folderPages(from)
	if err != nil {
		oplog.Logf("the pages of %s couldn't be listed: %v", from, err)
	}
	w := folderHeld{data: ac.Cfg.Data, dir: dir, listed: map[string]bool{}, holds: len(pages) > 0 || err != nil}
	for _, p := range pages {
		paths = append(paths, p.Path)
		w.listed[p.Path] = true
	}
	_ = filepath.WalkDir(dir, w.see)
	return paths, w.holds, w.others
}

// folderHeld: FolderHolds' walk of dir (in the wiki's folder data), the
// files of its pages listed: whether it holds anything, and the others.
type folderHeld struct {
	data, dir string
	listed    map[string]bool
	holds     bool
	others    []string
}

// see: FolderHolds' look at one entry of the walk.
func (w *folderHeld) see(p string, d fs.DirEntry, err error) error {
	top := filepath.Dir(p) == w.dir && (filepath.Base(p) == taskfiles.DirName || filepath.Base(p) == "_assets")
	switch {
	case top && err == nil && d.IsDir():
		return fs.SkipDir // a real folder (a link's entry is no folder): SkipDir on a file would skip the rest
	case err != nil && !(p == w.dir && errors.Is(err, fs.ErrNotExist)):
		w.holds = true
		w.other(p) // what it holds isn't known
	case err == nil && !d.IsDir():
		w.holds = true
		if !w.listed[p] && !top && d.Type()&fs.ModeSymlink == 0 {
			w.other(p)
		}
	}
	return nil
}

// other: p is among what else the folder holds.
func (w *folderHeld) other(p string) {
	rel, _ := filepath.Rel(w.data, p)
	w.others = append(w.others, filepath.ToSlash(rel))
}

// UploadsKept: the uploads folder (_assets/) of the place's folder from
// holds a file (a link too), or can't be read all through, so it may:
// what End leaves closed with the space and Restore brings back
// (RemovePlaceFolder).
func (ac *Access) UploadsKept(from string) bool {
	return len(ac.uploads(from, true)) > 0
}

// UploadFiles: the files of the uploads folder (_assets/) of the place's
// folder from, by paths in the wiki, and a part of it that can't be read,
// but a link (removed alone, what it leads to kept): what Make private's
// end deletes with the folder (RemovePlaceFolder), which git must keep.
func (ac *Access) UploadFiles(from string) []string {
	return ac.uploads(from, false)
}

// uploads: UploadFiles, and the links in from/_assets too where links,
// then stopping at the first (UploadsKept asks only whether there is one).
func (ac *Access) uploads(from string, links bool) []string {
	dir := filepath.Join(ac.Cfg.Data, from, "_assets")
	if Missing(dir) {
		return nil
	}
	var files []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err == nil && d.IsDir():
			return nil
		case err == nil && d.Type()&fs.ModeSymlink != 0 && !links:
			return nil
		}
		rel, _ := filepath.Rel(ac.Cfg.Data, p)
		files = append(files, filepath.ToSlash(rel)) // a file, or a part that can't be read
		if links {
			return fs.SkipAll
		}
		return nil
	})
	return files
}

// RemovePlaceFolder deletes what is left of a place's folder (pages,
// files), in one commit with the message given; its task folder
// (_tasks/) stays where it is, untouched: the place's lists close with it
// and come back with it (an ended space restored), and nothing of them is
// lost to a removal. So do its uploads (_assets/) where keepUploads: an
// End's, which Restore brings back; Make private's end, never restored,
// deletes them.
func (ac *Access) RemovePlaceFolder(user Asker, folder, message string, keepUploads bool) error {
	dir := filepath.Join(ac.Cfg.Data, folder)
	if !pagefiles.IsDir(dir) {
		return nil
	}
	// A link to a folder is never read through: what it leads to isn't the
	// place's (OwnerHolds refuses it first; this holds beside the removal).
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return fmt.Errorf("%s is not a folder", folder)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var removed []string
	for _, e := range entries {
		if e.Name() == taskfiles.DirName || keepUploads && e.Name() == "_assets" {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if err := os.RemoveAll(p); err != nil {
			return err
		}
		removed = append(removed, p)
	}
	_ = os.Remove(dir) // fails where its task folder or uploads are left
	ac.ForgetUsage()
	if len(removed) == 0 {
		return nil
	}
	_, err = ac.Land(store.Landing{User: user.Name, Message: message, Paths: removed})
	return pagefiles.NotCommitted(err)
}

// Missing: there is nothing at path, as far as it can be told: a path that
// can't be looked at is there.
func Missing(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, os.ErrNotExist)
}
