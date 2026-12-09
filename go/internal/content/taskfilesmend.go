// A task's files on disk outside the task's space: a move whose files
// can't go along is refused before anything is written (MayCarryTaskFiles);
// and a task's files a start finds in another folder than its space's (a
// carry cut off, a wiki moved into spaces/ before the files went with their
// tasks) go to its space (MendTaskFiles). What of their past is closed is
// access/taskfilespast.go's.

package content

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// MayCarryTaskFiles: why the files of the task t can't go with it to the
// list name of owner to (CarryTaskFiles), nil when they can or there are
// none to move: in the folder they go to, something that is no folder
// where a folder is needed, or no file where a file goes (a file system
// that is full can't be told beforehand: MendTaskFiles ends that move at
// the next start). Asked before a write moves the task, so that a refusal
// leaves it all as it was.
func (cn *Content) MayCarryTaskFiles(t *access.Task, to access.Owner, name string) error {
	from := place.TaskFilesFolder(t.Owner, t.ID)
	dest := place.TaskFilesFolder(to, t.ID)
	if from == dest {
		return nil
	}
	src, root := filepath.Join(cn.Cfg.Data, filepath.FromSlash(from)), filepath.Join(cn.Cfg.Data, filepath.FromSlash(dest))
	if st, err := os.Lstat(src); err != nil || !st.IsDir() {
		return nil
	}
	in := ""
	_ = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil || in != "" {
			return filepath.SkipAll
		}
		rel, _ := filepath.Rel(src, p)
		st, lerr := os.Lstat(filepath.Join(root, rel))
		switch {
		case lerr != nil:
		case d.IsDir() && !st.IsDir(), !d.IsDir() && !st.Mode().IsRegular():
			in = filepath.ToSlash(filepath.Join(dest, rel))
		}
		return nil
	})
	if in != "" {
		return refusal.RefuseAs(refusal.RefusedConflict, msgTaskFilesStay, name, in)
	}
	return nil
}

// MendTaskFiles: at start, with users, the files of each task that lie in
// another folder than its space's (a carry cut off by a kill or a full
// disk, a wiki moved into spaces/ before the files went with their tasks,
// where they lie in the main space's folder and answer no one) go to its
// space's, and the files a new task's dialog left in the main space's
// folder to its uploader's own; each said in the log, all in one commit by
// Zonewiki. Where the folder they go to has a file of the same name (an
// upload since, which may be newer), that one stays and the leftover goes
// beside it under a free name, unless it holds the same bytes (pagefiles.MendInto):
// no file leaves the disk without going into that commit where it then
// lies. Only toward the task's own space, or the uploader's: a folder of
// no task, and one that already is where it belongs, stays.
func (cn *Content) MendTaskFiles() {
	if cn.Settings().Users == nil {
		return
	}
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	type move struct{ id, here, to string }
	var moves []move
	for _, folder := range cn.TaskFilesFolders() {
		entries, _ := os.ReadDir(filepath.Join(cn.Cfg.Data, filepath.FromSlash(folder)))
		for _, e := range entries {
			id := e.Name()
			if !e.IsDir() || !place.TaskFolderRE.MatchString(id) {
				continue
			}
			here := folder + "/" + id
			if to, ok := cn.taskFilesHome(id, here); ok && to != here {
				moves = append(moves, move{id, here, to})
			}
		}
	}
	var paths []string
	cn.TaskFiles.Hold() // after the tasks are found (Find reads as a reader does)
	for _, m := range moves {
		src, dest := filepath.Join(cn.Cfg.Data, filepath.FromSlash(m.here)), filepath.Join(cn.Cfg.Data, filepath.FromSlash(m.to))
		if err := pagefiles.MendInto(src, dest); err != nil {
			oplog.Logf("the files of the task %s lie in %s/, not in its space's folder, and can't go to %s/: %v", m.id, m.here, m.to, err)
		} else {
			oplog.Logf("the files of the task %s lay in %s/, not in its space's folder: moved to %s/", m.id, m.here, m.to)
		}
		paths = append(paths, src, dest)
	}
	cn.TaskFiles.Release()
	if len(paths) > 0 {
		if _, err := cn.Land(store.Landing{User: "", Message: commitwords.TaskFilesMended.Say(), Paths: paths}); err != nil {
			oplog.Logf("the tasks' files moved to their spaces can't be committed: %v", err)
		}
	}
}

// taskFilesHome: where the files of the task id found at here (a folder
// of _tasks/files/) belong: its task's space's folder; for an id no task
// has, its dialog's uploader's own space's where they lie in the main
// space's folder; ok false for any other (a task deleted for good, an
// uploader's record gone): it stays.
func (cn *Content) taskFilesHome(id, here string) (string, bool) {
	if t := cn.TaskFiles.Find(id); t != nil && t.ID == id {
		return place.TaskFilesFolder(t.Owner, id), true
	}
	if by := cn.UnsavedBy(id); by != "" && here == place.TaskFilesFolder(taskmodel.SharedOwner, id) {
		return place.TaskFilesFolder(taskmodel.UserOwner(by), id), true
	}
	return "", false
}

// TaskFolderElsewhere: some space's folder other than owner's holds a
// folder of the task id's files: a deleted task's of another space, a
// dialog's not saved, which a task restored or imported under that id into
// owner's space must not take up (it is skipped, as a task whose id is
// there). So does owner's own folder where it is the main space's and
// holds files of an id whose files lay there before the upgrade (MixedPast:
// a task deleted for good then, a private or a group's task's, is no one's),
// unless the task comes back as Zonewiki had it (known: the undo of its
// delete).
func (cn *Content) TaskFolderElsewhere(id string, owner access.Owner, known bool) bool {
	mine := place.TaskFilesFolder(owner, id)
	for _, folder := range cn.TaskFilesFolders() {
		here := folder + "/" + id
		if here == mine {
			if !known && cn.ClosedTaskFilesPast(here+"/", "") && pagefiles.Exists(filepath.Join(cn.Cfg.Data, filepath.FromSlash(here))) {
				return true
			}
			continue
		}
		if _, err := os.Lstat(filepath.Join(cn.Cfg.Data, filepath.FromSlash(here))); !errors.Is(err, fs.ErrNotExist) {
			return true
		}
	}
	return false
}
