// What a start takes away of the writes a kill cut off before their
// rename: their temp files (atomicfile.TempGlob) in the pages' folders and
// the uploads' (SweepAtStart), found by the start's one walk of the wiki.

package content

import (
	"os"
	"path/filepath"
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
// ones too. Only a file in the writer's own form (atomicfile.IsTemp), a
// regular one (a link is never followed nor removed), last changed before
// before (the process's start: a write running now is newer) and one git
// doesn't track (untracked: a git error leaves them all) is taken away:
// a person's file of a name like it is left. A folder that can't be read
// is said in the log and left.
func (cn *Content) SweepAtStart(before time.Time) []string {
	marks, temps := cn.StartWalk()
	for _, glob := range place.UploadFolderGlobs() {
		dirs, _ := filepath.Glob(filepath.Join(cn.Cfg.Data, filepath.FromSlash(glob)))
		for _, dir := range dirs {
			found, err := atomicfile.TempsIn(dir)
			if err != nil {
				oplog.Logf("can't read all of %s for the temp files of cut-off uploads (%v): what wasn't read is left", dir, err)
			}
			temps = append(temps, found...)
		}
	}
	var old []string
	for _, f := range temps {
		if st, err := os.Lstat(f); err == nil && st.Mode().IsRegular() && st.ModTime().Before(before) {
			old = append(old, f)
		}
	}
	for _, f := range cn.untracked(old) {
		if err := os.Remove(f); err == nil {
			oplog.Logf("took away %s, the temp file of a write cut off", f)
		}
	}
	return marks
}
