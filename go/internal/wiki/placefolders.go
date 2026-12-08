// What is done to a place's folder (docs/spec/users.md, A space ended):
// its pages moved into another place's folder (with every link to them in
// that place re-pointed and the files they show) or deleted when the place
// ends, what no page shows removed after them, and whether it has a
// history. A place's folder is one folder with a name and a history,
// whoever is in the place: the functions here take the folder as place.go
// gives it, and the words that say what is done from the caller, which
// knows what the place is. Who is in a group, who owns it, who may rename
// or end it and which names are taken are groups.go's; this file uses
// nothing groups.go declares (TestAPlacesFolderNeedsNoGroupsPage).

package wiki

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"zonewiki/internal/history"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"

	"zonewiki/internal/oplog"
	"zonewiki/internal/taskfiles"
)

// folderHasHistory: git has a commit that touched something in one of the
// folders (a place's, by the names it is or was kept under: SpaceFolders,
// UserFolders), in any case, as PlaceOf and HistoryPlaceOf read a path
// ("Groups/Dev/x" is dev's), whatever is there now; false without git.
// A log git couldn't give (a timeout, a broken object) is no proof of no
// past: the folders have one then, unless git says it has no commit at
// all, as a repository just made has none, or there is no repository
// (logFinds).
func (wk *Wiki) folderHasHistory(folders ...string) bool {
	if !wk.Cfg.GitEnabled {
		return false
	}
	args := []string{"log", "-1", "--format=%H", "--"}
	for _, f := range folders {
		args = append(args, ":(icase,literal)"+f)
	}
	return wk.logFinds(wk.RunGitEnv(history.GitTimeout, "", []string{"GIT_LITERAL_PATHSPECS=0"}, args...))
}

// logFinds: a git log asked for one commit (r, its answer) found one,
// for whether a name has a past: a log git couldn't give counts as one
// that did, unless the repository has no commit at all. No repository
// (a folder never started as a wiki): nothing found.
func (wk *Wiki) logFinds(r store.GitResult) bool {
	if !pagefiles.Exists(filepath.Join(wk.Cfg.Data, ".git")) {
		return false
	}
	if r.Code != 0 {
		return wk.LogError(r, "log") != nil
	}
	return strings.TrimSpace(r.Stdout) != ""
}

// folderLies: one of the folders (as place.go gives them: SpaceFolders,
// UserFolders) lies on disk in the wiki, in any case (EqualFold, wider
// than git's ASCII: on disk more names are taken, never fewer), whatever
// is in it: for whether a name is taken.
func (wk *Wiki) folderLies(folders ...string) bool {
	for _, f := range folders {
		if liesFolded(wk.Cfg.Data, strings.Split(f, "/")) {
			return true
		}
	}
	return false
}

// liesFolded: the path of names lies in dir, each name in any case
// (EqualFold), each but the last a folder, the last anything.
func liesFolded(dir string, names []string) bool {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !strings.EqualFold(e.Name(), names[0]) {
			continue
		}
		if len(names) == 1 || e.IsDir() && liesFolded(filepath.Join(dir, e.Name()), names[1:]) {
			return true
		}
	}
	return false
}

// folderMoveRefused: why the pages in the folder from can't move to to
// (where they would be the same path below it) for user, who moves a
// place's folder whole: one would land where SafePath opens no page (a
// link on the way), or would become a guide there that wasn't one where it
// was (a page a guide pulls in: only who writes the guide writes those,
// guideRefused, as the assistants that read the guide follow them). A place's folder
// moves with its pages whoever wrote them (a group renamed or ended, by
// who manages it), so where they come from isn't asked, but where they
// land is, as a move asks it (checkTarget).
func (wk *Wiki) folderMoveRefused(user Asker, from, to string) error {
	for _, p := range wk.SortedPages() {
		rest, ok := strings.CutPrefix(p.Slug, from+"/")
		if !ok {
			continue
		}
		n := to + "/" + rest
		switch {
		case wk.SafePath(n) == "":
			return refusal.Refuse(msgPlaceFolderCantBePage, n)
		case wk.guideRefused(user, n) && !wk.guideRefused(user, p.Slug):
			return refusal.RefuseAs(refusal.RefusedReadOnly, msgPlaceFolderWouldBeGuide, n)
		}
	}
	return nil
}

// folderHolds: the files of the pages in the folder from (and below it),
// A–Z by slug, and whether it holds anything at all but its task folder
// (_tasks/) and its uploads (_assets/), which stay with the place
// (removePlaceFolder): pages, other files; a part of it that can't be read
// holds something, so it is never taken for empty, as does an _assets or
// _tasks that is no real folder (a file, a link), and a page the index
// holds.
func (wk *Wiki) folderHolds(from string) (paths []string, holds bool) {
	dir := filepath.Join(wk.Cfg.Data, from)
	for _, p := range wk.SortedPages() {
		if strings.HasPrefix(p.Slug, from+"/") {
			paths = append(paths, p.Path)
		}
	}
	tasks, uploads := filepath.Join(dir, taskfiles.DirName), filepath.Join(dir, "_assets")
	holds = len(paths) > 0
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		switch {
		case (p == tasks || p == uploads) && err == nil && d.IsDir():
			return fs.SkipDir // a real folder (a link's entry is no folder): SkipDir on a file would skip the rest
		case err != nil && !(p == dir && errors.Is(err, fs.ErrNotExist)):
			holds = true
		case err == nil && !d.IsDir():
			holds = true
		}
		return nil
	})
	return paths, holds
}

// uploadsKept: the uploads folder (_assets/) of the place's folder from
// holds a file, or can't be read all through, so it may: what End leaves
// closed with the space and Restore brings back (removePlaceFolder).
func (wk *Wiki) uploadsKept(from string) bool {
	dir := filepath.Join(wk.Cfg.Data, from, "_assets")
	if missing(dir) {
		return false
	}
	found := errors.New("found")
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			return nil
		}
		return found // a file, or a part that can't be read
	})
	return err != nil
}

// moveFolderInto moves the pages of a place's folder from (paths, their
// files: folderHolds) to folder, a folder of another place that isn't
// there yet, with the links on that place's pages re-pointed and the files
// they show, so who sees that place sees them; what else is left in from,
// but its uploads, goes with it (it stays in git). The links on the pages of every other
// place stay as they were: who reads there isn't told where the pages
// went, and nothing is written in a place the mover may not be in. Its
// uploads (_assets/) stay where they are, the originals of the copies the
// pages took along too, closed with the space (removePlaceFolder). Which
// place folder is in, and whether user may move the pages there, is the
// caller's to have asked. moved is the message of the commit that brings
// the pages in, which who is in the other place reads: it says nothing of
// the place they came from. left is the message of the commit that
// touches from alone, doing a log line's. Returns why nothing moved (err),
// or that it moved but not all of it is committed (uncommitted).
func (wk *Wiki) moveFolderInto(user Asker, from, folder string, paths []string, moved, left, doing string) (uncommitted, err error) {
	switch {
	case wk.SafePath(folder+"/page") == "":
		return nil, pagefiles.UnsafeRefusal(folder, true)
	case pagefiles.Exists(filepath.Join(wk.Cfg.Data, filepath.FromSlash(folder))):
		return nil, refusal.RefuseAs(refusal.RefusedExists, msgShareFolderExists, folder)
	}
	if err := wk.folderMoveRefused(user, from, folder); err != nil {
		return nil, err
	}
	if len(paths) > 0 {
		keep := func() error {
			_, err := wk.keepPendingPages(paths, from+"/")
			return err
		}
		if _, _, err := wk.moveFolder(user, from, folder, moved, keep); err != nil {
			if _, linksOnly := err.(*linksLeft); !linksOnly && !pagefiles.WrittenAnyway(err) {
				return nil, err // nothing moved
			}
			uncommitted = err
			oplog.Logf("%s: %s", doing, errDetail(err))
		}
		wk.WatchesMoved(user, nil, from, folder, true) // the place moved whole: every watch in it, as its pages
	}
	// What else is left goes with the folder (it stays in git), but for
	// its task folder and its uploads (removePlaceFolder).
	if err := wk.removePlaceFolder(user, from, left, true); err != nil {
		uncommitted = errOr(uncommitted, err)
	}
	return uncommitted, nil
}

// deletePlaceFolder deletes the pages of a place's folder (paths:
// folderHolds) and what else is in it but its task folder, and but its
// uploads where keepUploads (End's: they come back with Restore, for the
// pages restored from its Deleted Pages too), in one commit with the
// message given; what it deletes stays in git. Returns why nothing was
// deleted (err), or that it was but isn't committed (uncommitted).
func (wk *Wiki) deletePlaceFolder(user Asker, folder string, paths []string, message string, keepUploads bool) (uncommitted, err error) {
	if _, err := wk.keepPendingPages(paths, folder+"/"); err != nil {
		return nil, err
	}
	if err := wk.removePlaceFolder(user, folder, message, keepUploads); err != nil {
		if !pagefiles.WrittenAnyway(err) {
			return nil, err
		}
		uncommitted = err
	}
	return uncommitted, nil
}

// removePlaceFolder deletes what is left of a place's folder (pages,
// files), in one commit with the message given; its task folder
// (_tasks/) stays where it is, untouched: the place's lists close with it
// and come back with it (an ended space restored), and nothing of them is
// lost to a removal. So do its uploads (_assets/) where keepUploads: an
// End's, which Restore brings back; Make private's end, never restored,
// deletes them.
func (wk *Wiki) removePlaceFolder(user Asker, folder, message string, keepUploads bool) error {
	dir := filepath.Join(wk.Cfg.Data, folder)
	if !pagefiles.IsDir(dir) {
		return nil
	}
	// A link to a folder is never read through: what it leads to isn't the
	// place's (ownerHolds refuses it first; this holds beside the removal).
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
	wk.ForgetUsage()
	if len(removed) == 0 {
		return nil
	}
	return pagefiles.NotCommitted(wk.GitCommit(user.Name, message, removed...))
}

// missing: there is nothing at path, as far as it can be told: a path that
// can't be looked at is there.
func missing(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, os.ErrNotExist)
}
