// What is done to a place's folder (docs/spec/spaces.md, A space ended):
// moved to another place's folder with all that is in it (its pages with
// every link to them re-pointed, the files they show and those no page
// shows, its task lists and tasks, a home Zonewiki wrote), its pages moved
// into another place or deleted when the place ends, and whether it has a
// history. A place's folder is one folder with a name
// and a history, whoever is in the place: the functions here take the
// folder as place.go gives it, and the words that say what is done from
// the caller, which knows what the place is. Who is in a group, who owns
// it, who may rename or end it and which names are taken are groups.go's,
// which decides and calls here (a group renamed: its folder moved); this
// file uses nothing groups.go declares (TestAPlacesFolderNeedsNoGroupsPage).

package wiki

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// folderHasHistory: git has a commit that touched something in one of the
// folders (a place's, by the names it is or was kept under: GroupFolders,
// UserFolders), in any case, as PlaceOf and HistoryPlaceOf read a path
// ("Groups/Dev/x" is dev's), whatever is there now; false without git.
func (wk *Wiki) folderHasHistory(folders ...string) bool {
	if !wk.Cfg.GitEnabled {
		return false
	}
	args := []string{"log", "-1", "--format=%H", "--"}
	for _, f := range folders {
		args = append(args, ":(icase,literal)"+f)
	}
	return strings.TrimSpace(wk.RunGitEnv(GitTimeout, "", []string{"GIT_LITERAL_PATHSPECS=0"}, args...).Stdout) != ""
}

// folderLies: one of the folders (each two names, as place.go gives them:
// GroupFolders, UserFolders) lies on disk in the wiki, in any case
// (EqualFold, wider than git's ASCII: on disk more names are taken, never
// fewer), whatever is in it: for whether a name is taken.
func (wk *Wiki) folderLies(folders ...string) bool {
	top, _ := os.ReadDir(wk.Cfg.Data)
	for _, f := range folders {
		dir, name, _ := strings.Cut(f, "/")
		for _, d := range top {
			if !d.IsDir() || !strings.EqualFold(d.Name(), dir) {
				continue
			}
			inside, _ := os.ReadDir(filepath.Join(wk.Cfg.Data, d.Name()))
			for _, e := range inside {
				if strings.EqualFold(e.Name(), name) {
					return true
				}
			}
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
			return Refuse(msgPlaceFolderCantBePage, n)
		case wk.guideRefused(user, n) && !wk.guideRefused(user, p.Slug):
			return RefuseAs(RefusedReadOnly, msgPlaceFolderWouldBeGuide, n)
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
func (wk *Wiki) movePlaceFolder(user Asker, folder, newFolder, what, doing, whose string, homeAnew func(text string) (string, bool)) error {
	dir, newDir := filepath.Join(wk.Cfg.Data, folder), filepath.Join(wk.Cfg.Data, newFolder)
	if !IsDir(dir) {
		return nil
	}
	var paths []string
	for _, p := range wk.SortedPages() {
		if strings.HasPrefix(p.Slug, folder+"/") {
			paths = append(paths, p.Path)
		}
	}
	var after error // the pages moved, but not all of it is committed
	if len(paths) > 0 {
		if _, err := wk.keepPendingPages(paths, folder+"/"); err != nil {
			return err
		}
		if _, _, err := wk.moveFolder(user, folder, newFolder, what+": "+folder+"/ is "+newFolder+"/", nil); err != nil {
			if _, linksOnly := err.(*linksLeft); !linksOnly && !WrittenAnyway(err) {
				return err // nothing moved
			}
			// The pages moved: the rest of the folder follows them, and what
			// went wrong (a link, the commit) is said after.
			after = err
			Logf("%s: %s", doing, errDetail(err))
		}
	}
	// What no page shows stays with the place: the rest of the folder, its
	// task lists and tasks among it (_tasks/): no task is written meanwhile,
	// and no reader reads between the two folders.
	var rest, dirs []string
	var moveErr error
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	wk.TaskFiles.Hold()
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
		if Exists(to) {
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
	if home := filepath.Join(newDir, "index.md"); Exists(home) {
		if text, err := ReadText(home); err == nil {
			if anew, ok := homeAnew(text); ok {
				if err := WriteText(home, anew); err == nil {
					rest = append(rest, home)
				}
			}
		}
	}
	wk.TaskFiles.Release()
	if len(rest) > 0 {
		if err := NotCommitted(wk.GitCommit(user.Name, what+": the files in "+newFolder+"/", rest...)); err != nil {
			return err
		}
	}
	if WrittenAnyway(after) {
		return after
	}
	if moveErr != nil {
		// The pages are in the new folder: the place has moved, but for a file.
		return &WriteError{msg: whose + " pages are in " + newFolder + "/, but a file stayed in " + folder + "/", err: moveErr, written: true}
	}
	return nil
}

// folderHolds: the files of the pages in the folder from (and below it),
// A–Z by slug, and whether it holds anything at all: pages, files.
func (wk *Wiki) folderHolds(from string) (paths []string, holds bool) {
	dir := filepath.Join(wk.Cfg.Data, from)
	for _, p := range wk.SortedPages() {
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

// moveFolderInto moves the pages of a place's folder from (paths, their
// files: folderHolds) to folder, a folder of another place that isn't
// there yet, with the links on that place's pages re-pointed and the files
// they show, so who sees that place sees them; what else is left in from
// goes with it (it stays in git). The links on the pages of every other
// place stay as they were: who reads there isn't told where the pages
// went, and nothing is written in a place the mover may not be in. Which
// place folder is in, and whether user may move the pages there, is the
// caller's to have asked. moved is the message of the commit that brings
// the pages in, which who is in the other place reads: it says nothing of
// the place they came from. what begins the message of the commit that
// touches from alone, doing a log line's. Returns why nothing moved (err),
// or that it moved but not all of it is committed (uncommitted).
func (wk *Wiki) moveFolderInto(user Asker, from, folder string, paths []string, moved, what, doing string) (uncommitted, err error) {
	switch {
	case wk.SafePath(folder+"/page") == "":
		return nil, Refuse(msgPageHiddenFolderQuoted, folder)
	case Exists(filepath.Join(wk.Cfg.Data, filepath.FromSlash(folder))):
		return nil, RefuseAs(RefusedExists, msgShareFolderExists, folder)
	}
	if err := wk.folderMoveRefused(user, from, folder); err != nil {
		return nil, err
	}
	if len(paths) > 0 {
		if _, err := wk.keepPendingPages(paths, from+"/"); err != nil {
			return nil, err
		}
		into := wk.PlaceOf(folder + "/page")
		if _, _, err := wk.moveFolder(user, from, folder, moved, &into); err != nil {
			if _, linksOnly := err.(*linksLeft); !linksOnly && !WrittenAnyway(err) {
				return nil, err // nothing moved
			}
			uncommitted = err
			Logf("%s: %s", doing, errDetail(err))
		}
		wk.WatchesMoved(user, nil, from, folder, true) // the place moved whole: every watch in it, as its pages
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
func (wk *Wiki) deletePlaceFolder(user Asker, folder string, paths []string, message string) (uncommitted, err error) {
	if _, err := wk.keepPendingPages(paths, folder+"/"); err != nil {
		return nil, err
	}
	if err := wk.removePlaceFolder(user, folder, message); err != nil {
		if !WrittenAnyway(err) {
			return nil, err
		}
		uncommitted = err
	}
	return uncommitted, nil
}

// removePlaceFolder deletes what is left of a place's folder (pages,
// files), in one commit with the message given.
func (wk *Wiki) removePlaceFolder(user Asker, folder, message string) error {
	dir := filepath.Join(wk.Cfg.Data, folder)
	if !IsDir(dir) {
		return nil
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	wk.forgetUsage()
	return NotCommitted(wk.GitCommit(user.Name, message, dir))
}
