// What a start takes away of the writes a kill cut off before their
// rename: their temp files (atomicfile.TempGlob) in the pages' folders and
// the uploads' (SweepAtStart), found by the start's one walk of the wiki;
// and the old files the landings a stop cut off set aside (.zone/aside,
// sweepAsides).

package pages

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
)

// SweepAtStart: the start's one walk of the wiki (StartWalk), which hands
// back StrayMarks for the start's warning, and the temp files of writes a
// kill cut off taken away, each said in the log: those in the folders the
// walk goes into (a page's write, a batch's staging) and in every uploads'
// folder (atomicfile.TempsIn: an upload's write, an import's), short-named
// ones too, never in a folder reached through a link
// (cutTempsRealFolder). Only a file in the writer's own form (atomicfile.IsTemp), a
// regular one (a link is never followed nor removed), last changed before
// before (the process's start: a write running now is newer) and one git
// doesn't track (untracked: a history git can't be asked about leaves
// them all), nor in a repository of a person's own inside the wiki
// (cutTempsInnerRepo: a store's folder is the wiki's own), is taken
// away; and the packs a stopped git left in each of the wiki's
// repositories (store.Repositories, cutPacks). A folder that can't be read is said in the
// log and left; where the stores can't be listed (Repositories' error:
// a store table refused), no temp file or pack is taken, said in the
// log. First .zone/aside is cleared (sweepAsides), but the folders
// failed take-backs kept.
func (pg *Pages) SweepAtStart(before time.Time) []string {
	sweepAsides(pg.Cfg.Data)
	repos, err := pg.Store.Repositories()
	if err != nil {
		oplog.Logf("the wiki's stores can't be listed (%v): the temp files and packs of writes a kill cut off are left", err)
		marks, _ := pg.StartWalk()
		return marks
	}
	var stores []string
	for _, r := range repos {
		stores = append(stores, r.Dir)
	}
	marks, temps := pg.StartWalk()
	for _, glob := range place.UploadFolderGlobs() {
		dirs, _ := filepath.Glob(filepath.Join(pg.Cfg.Data, filepath.FromSlash(glob)))
		for _, dir := range dirs {
			if !cutTempsRealFolder(pg.Cfg.Data, dir) {
				continue // reached through a link: not the wiki's to sweep
			}
			found, err := atomicfile.TempsIn(dir)
			if err != nil {
				oplog.Logf("can't read all of %s for the temp files of cut-off uploads (%v): what wasn't read is left", dir, err)
			}
			temps = append(temps, found...)
		}
	}
	var old []string
	for _, f := range temps {
		if st, err := os.Lstat(f); err == nil && st.Mode().IsRegular() && st.ModTime().Before(before) && !cutTempsInnerRepo(pg.Cfg.Data, stores, f) {
			old = append(old, f)
		}
	}
	for _, f := range pg.untracked(old) {
		if err := os.Remove(f); err == nil {
			oplog.Logf("took away %s, the temp file of a write cut off", f)
		}
	}
	for _, dir := range stores {
		cutPacks(pg.Cfg.Data, dir, before)
	}
	return marks
}

// sweepAsides: .zone/aside, where the git store's landings set their old
// files aside (gitstore's aside.go), cleared: at start only, before
// anything lands (never while serving, where a landing's asides are its
// take-back). A folder a failed take-back kept (kept-<n>, gitstore's
// keptFolder: it may hold an old file's only copy) is left and said in
// the log at every start; an entry that can't be taken away, or a folder
// that can't be read, is said in the log and left. A .zone/aside that is
// a link is never followed: the link alone is taken away.
func sweepAsides(data string) {
	dir := filepath.Join(data, ".zone", "aside")
	if !cutTempsRealFolder(data, dir) {
		if st, err := os.Lstat(dir); err == nil && st.Mode()&fs.ModeSymlink != 0 {
			oplog.Logf("%s is a link, never a landing's: the link taken away, not what it reaches", dir)
			_ = os.Remove(dir)
		}
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		oplog.Logf("can't read %s for the old files of landings a stop cut off (%v): they are left", dir, err)
	}
	for _, e := range entries {
		f := filepath.Join(dir, e.Name())
		if e.IsDir() && strings.HasPrefix(e.Name(), "kept-") {
			oplog.Logf("%s holds old files a failed write couldn't put back: left, to be put back or removed by hand", f)
		} else if err := os.RemoveAll(f); err != nil {
			oplog.Logf("can't take away %s, the old files of a landing a stop cut off: %v", f, err)
		}
	}
	_ = os.Remove(dir) // where nothing is left in it
}

// cutPacks: the packs a git add or repack stopped while it wrote them left
// in the wiki's repository at repo, a folder in data or data itself
// (tmp_pack_* in .git/objects/pack: a kill, a
// host's crash), as large as they got, which git never takes away: each
// regular one last changed before before (a git of this process is newer)
// taken away, said in the log, as is a removal that fails. Never in a
// packs' folder reached through a link (a .git that is a gitdir file has
// none here); one that can't be read is said in the log and left.
func cutPacks(data, repo string, before time.Time) {
	dir := filepath.Join(repo, gitFolder, "objects", "pack")
	if !cutTempsRealFolder(data, dir) {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		oplog.Logf("can't read %s for the packs a stopped git left (%v): they are left", dir, err)
	}
	for _, e := range entries {
		info, err := e.Info()
		if !strings.HasPrefix(e.Name(), "tmp_pack_") || err != nil || !info.Mode().IsRegular() || !info.ModTime().Before(before) {
			continue
		}
		f := filepath.Join(dir, e.Name())
		if err := os.Remove(f); err != nil {
			oplog.Logf("can't take away %s, a pack a stopped git left: %v", f, err)
		} else {
			oplog.Logf("took away %s, a pack a stopped git left", f)
		}
	}
}

// gitFolder: a repository's folder, the wiki's or a person's.
const gitFolder = ".git"

// cutTempsInnerRepo: f is in a repository of its own inside the wiki (a
// .git, of any kind, or one that can't be looked at, in a folder between
// data and f, below the nearest of stores, the wiki's repositories'
// folders, whose own .git is the wiki's): the wiki's git calls its files
// untracked, so they are left.
func cutTempsInnerRepo(data string, stores []string, f string) bool {
	for dir := filepath.Dir(f); dir != data && len(dir) > len(data) && !slices.Contains(stores, dir); dir = filepath.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(dir, gitFolder)); !os.IsNotExist(err) {
			return true
		}
	}
	return false
}

// cutTempsRealFolder: dir (in data) is a folder there, and so is every
// folder it is in below data, none of them a link (Lstat), nor one that
// can't be looked at.
func cutTempsRealFolder(data, dir string) bool {
	rel, err := filepath.Rel(data, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return false
	}
	at := data
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		at = filepath.Join(at, part)
		if st, err := os.Lstat(at); err != nil || !st.IsDir() {
			return false
		}
	}
	return true
}
