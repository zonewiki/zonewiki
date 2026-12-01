// What is done to a place's folder (docs/spec/users.md, A group renamed,
// A group ended): moved to another place's folder with all that is in it
// (its pages with every link to them re-pointed, the files they show and
// those no page shows, its task lists and tasks, a home Zonewiki wrote),
// its pages moved to the shared wiki or deleted when the place ends, and
// whether it has a history. A place's folder is one folder with a name
// and a history, whoever is in the place: the functions here take the
// folder as place.go gives it, and the words that say what is done from
// the caller, which knows what the place is. Who is in a group, who owns
// it, who may rename or end it and which names are taken are groups.go's,
// which decides and calls here (a group renamed: its folder moved); this
// file uses nothing groups.go declares (TestAPlacesFolderNeedsNoGroupsPage).
package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// folderHasHistory: git has a commit that touched something in the folder
// (a place's, by the name it is kept under), whatever is there now; false
// without git.
func (wk *Wiki) folderHasHistory(folder string) bool {
	return wk.cfg.GitEnabled && strings.TrimSpace(wk.runGit("log", "-1", "--format=%H", "--", folder).Stdout) != ""
}

// folderMoveRefused: why the pages in the folder from can't move to to
// (where they would be the same path below it) for user, who moves a
// place's folder whole: one would land where safePath opens no page (a
// link on the way), or would become a guide there that wasn't one where it
// was (a page a shared guide pulls in: only an admin writes those,
// adminsOnly, as every user's assistant follows them). A place's folder
// moves with its pages whoever wrote them (a group renamed or ended, by
// who manages it), so where they come from isn't asked, but where they
// land is, as a move asks it (checkTarget).
func (wk *Wiki) folderMoveRefused(user asker, from, to string) error {
	for _, p := range wk.sortedPages() {
		rest, ok := strings.CutPrefix(p.Slug, from+"/")
		if !ok {
			continue
		}
		n := to + "/" + rest
		switch {
		case wk.safePath(n) == "":
			return refuseText("Nothing was moved: " + n + " can't be a page (a folder on the way is a link, or a name the files can't have).")
		case wk.adminsOnly(user, n) && !wk.adminsOnly(user, p.Slug):
			return refuseTextAs(refusedReadOnly, "Nothing was moved: "+n+" would be a page a guide pulls in, which every user's assistant follows, "+
				"so only an admin of this wiki changes it. Choose another name, or ask an admin.")
		}
	}
	return nil
}

// movePlaceFolder moves a place's folder to another place's (folder to
// newFolder, each as place.go gives it): its pages with every link to
// them re-pointed and the files they show (moveFolder), then what else
// lies there (a file no page shows), and a home that still says what
// Zonewiki wrote there says what homeAnew gives for it. Nothing to do for
// a place without a folder. The words are the caller's, which knows what
// the place is: what begins the commits' messages, doing a log line of a
// move that went wrong part way, whose the pages are in the message of a
// file that stayed behind.
func (wk *Wiki) movePlaceFolder(user asker, folder, newFolder, what, doing, whose string, homeAnew func(text string) (string, bool)) error {
	dir, newDir := filepath.Join(wk.cfg.Data, folder), filepath.Join(wk.cfg.Data, newFolder)
	if !isDir(dir) {
		return nil
	}
	var paths []string
	for _, p := range wk.sortedPages() {
		if strings.HasPrefix(p.Slug, folder+"/") {
			paths = append(paths, p.Path)
		}
	}
	var after error // the pages moved, but not all of it is committed
	if len(paths) > 0 {
		if _, err := wk.keepPendingPages(paths, folder+"/"); err != nil {
			return err
		}
		if _, _, err := wk.moveFolder(user, folder, newFolder, what+": "+folder+"/ is "+newFolder+"/"); err != nil {
			if _, linksOnly := err.(*linksLeft); !linksOnly && !writtenAnyway(err) {
				return err // nothing moved
			}
			// The pages moved: the rest of the folder follows them, and what
			// went wrong (a link, the commit) is said after.
			after = err
			logf("%s: %s", doing, errDetail(err))
		}
	}
	// What no page shows stays with the place: the rest of the folder, its
	// task lists and tasks among it (_tasks/): no task is written meanwhile,
	// and no reader reads between the two folders.
	var rest, dirs []string
	var moveErr error
	wk.taskFiles.Lock()
	defer wk.taskFiles.Unlock()
	wk.taskFiles.Hold()
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		to := filepath.Join(newDir, rel)
		if exists(to) {
			// It went along with a page that shows it (a copy, where another
			// page shows it too): the one left here goes. Another file by
			// that name stays where it is.
			was, err1 := os.ReadFile(p)
			is, err2 := os.ReadFile(to)
			if err1 == nil && err2 == nil && string(was) == string(is) && os.Remove(p) == nil {
				rest = append(rest, p)
			}
			return nil
		}
		if err = os.MkdirAll(filepath.Dir(to), 0o777); err == nil {
			err = os.Rename(p, to)
		}
		if err != nil && moveErr == nil {
			moveErr = err
		}
		if err == nil {
			rest = append(rest, p, to)
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- { // the deepest first
		_ = os.Remove(dirs[i]) // fails when not empty
	}
	if home := filepath.Join(newDir, "index.md"); exists(home) {
		if text, err := readText(home); err == nil {
			if anew, ok := homeAnew(text); ok {
				if err := writeText(home, anew); err == nil {
					rest = append(rest, home)
				}
			}
		}
	}
	wk.taskFiles.Release()
	if len(rest) > 0 {
		if err := notCommitted(wk.gitCommit(user.Name, what+": the files in "+newFolder+"/", rest...)); err != nil {
			return err
		}
	}
	if writtenAnyway(after) {
		return after
	}
	if moveErr != nil {
		// The pages are in the new folder: the place has moved, but for a file.
		return &writeError{msg: whose + " pages are in " + newFolder + "/, but a file stayed in " + folder + "/", err: moveErr, written: true}
	}
	return nil
}

// folderHolds: the files of the pages in the folder from (and below it),
// A–Z by slug, and whether it holds anything at all: pages, files.
func (wk *Wiki) folderHolds(from string) (paths []string, holds bool) {
	dir := filepath.Join(wk.cfg.Data, from)
	for _, p := range wk.sortedPages() {
		if strings.HasPrefix(p.Slug, from+"/") {
			paths = append(paths, p.Path)
		}
	}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			holds = true
		}
		return nil
	})
	return paths, holds
}

// moveFolderToShared moves the pages of a place's folder from (paths, their
// files: folderHolds) to folder, a folder of the shared wiki that isn't
// there yet, with every link re-pointed and the files they show, so
// everyone who uses the wiki sees them; what else is left in from goes
// with it (it stays in git). what begins the commits' messages, doing a
// log line's. Returns why nothing moved (err), or that it moved but not
// all of it is committed (uncommitted).
func (wk *Wiki) moveFolderToShared(user asker, from, folder string, paths []string, what, doing string) (uncommitted, err error) {
	switch {
	case wk.safePath(folder+"/page") == "":
		return nil, refuseText(strconv.Quote(folder) + ": pages can't go in folders starting with '_' or '.'")
	case !wk.placeOf(folder + "/page").shared():
		return nil, refuseText(strconv.Quote(folder) + " is no folder of the shared wiki: the pages go where everyone sees them")
	case exists(filepath.Join(wk.cfg.Data, filepath.FromSlash(folder))):
		return nil, refuseTextAs(refusedExists, "There is a folder "+strconv.Quote(folder)+" in the wiki already: give the pages' folder another name.")
	}
	if err := wk.folderMoveRefused(user, from, folder); err != nil {
		return nil, err
	}
	if len(paths) > 0 {
		if _, err := wk.keepPendingPages(paths, from+"/"); err != nil {
			return nil, err
		}
		if _, _, err := wk.moveFolder(user, from, folder, what+": "+from+"/ is "+folder+"/"); err != nil {
			if _, linksOnly := err.(*linksLeft); !linksOnly && !writtenAnyway(err) {
				return nil, err // nothing moved
			}
			uncommitted = err
			logf("%s: %s", doing, errDetail(err))
		}
		wk.watchesMoved(user, nil, from, folder, true) // the place moved whole: every watch in it, as its pages
	}
	// What no page shows goes with the folder (it stays in git).
	if err := wk.removePlaceFolder(user, from, what+": the files no page showed"); err != nil {
		uncommitted = errOr(uncommitted, err)
	}
	return uncommitted, nil
}

// deletePlaceFolder deletes the pages of a place's folder (paths:
// folderHolds) and what else is in it (they stay in git), in one commit
// with the message given. Returns why nothing was deleted (err), or that
// it was but isn't committed (uncommitted).
func (wk *Wiki) deletePlaceFolder(user asker, folder string, paths []string, message string) (uncommitted, err error) {
	if _, err := wk.keepPendingPages(paths, folder+"/"); err != nil {
		return nil, err
	}
	if err := wk.removePlaceFolder(user, folder, message); err != nil {
		if !writtenAnyway(err) {
			return nil, err
		}
		uncommitted = err
	}
	return uncommitted, nil
}

// removePlaceFolder deletes what is left of a place's folder (pages,
// files), in one commit with the message given.
func (wk *Wiki) removePlaceFolder(user asker, folder, message string) error {
	dir := filepath.Join(wk.cfg.Data, folder)
	if !isDir(dir) {
		return nil
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	wk.forgetUsage()
	return notCommitted(wk.gitCommit(user.Name, message, dir))
}
