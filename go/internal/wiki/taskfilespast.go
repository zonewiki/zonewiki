// A task's files in the history and on disk outside the task's space: what
// the history holds under a space's _tasks/files/<id>/ is that space's past
// (seesTaskFilesPast), but for what the main space's folder holds from when
// every task's files were kept there (mixedPast), closed to everyone; a
// move whose files can't go along is refused before anything is written
// (mayCarryTaskFiles); and a task's files a start finds in another folder
// than its space's (a carry cut off, a wiki moved into spaces/ before the
// files went with their tasks) go to its space (MendTaskFiles).

package wiki

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/taskmodel"
)

// mixedPastFile: the file in .zone/ that keeps mixedPast's ids.
const mixedPastFile = "task-files-mixed.json"

// seesTaskFilesPast: user may read what the history holds of the task
// id's files at rel, in the folder of the place p (HistoryPlaceOf): who is
// in that space, whether or not they see the task now (one that moved
// away, one deleted for good), and no one else, the task's readers
// elsewhere neither: only that space's tasks' files are ever committed
// there (a new task's dialog's wait in its uploader's own space,
// taskFilesOwner). Never a visitor, who sees no task. In the main space's
// folder no one reads the past of a task in mixedPast, which may have been
// any space's.
func (wk *Wiki) seesTaskFilesPast(user Asker, rel, id string, p Place) bool {
	if user.Name == Visitor || !taskFolderRE.MatchString(id) {
		return false
	}
	if wk.Settings().Users != nil && mainTaskFile(rel) && wk.mixedPast()[strings.ToLower(id)] {
		return false
	}
	return p.Sees(wk, user)
}

// mixedPast: the ids (in lower case) of the tasks whose files the history
// holds in the main space's _tasks/files/ as it was when this Zonewiki
// first asked: before then a task's files lay there whatever its task's
// space (a private task's, a group's), so that past is no space's; after,
// only the main space's tasks' files are committed there. Read from
// .zone/ (mixedPastFile), or made from the history (every path of git's
// log that taskFileAt reads in the main space's folder, in any case) and
// kept there, once: what is made later, from a longer history, would close
// the main space's own past too. A file that can't be read is made again
// (it closes more, never less); one that can't be written is said, and
// the ids are kept for as long as Zonewiki runs.
func (wk *Wiki) mixedPast() map[string]bool {
	m := &wk.mixedTaskPast
	m.Lock()
	defer m.Unlock()
	path := wk.StatePath(mixedPastFile)
	if m.ids != nil && m.path == path {
		return m.ids
	}
	m.path, m.ids = path, map[string]bool{}
	var kept struct {
		IDs []string `json:"ids"`
	}
	if raw, err := os.ReadFile(path); err == nil && json.Unmarshal(raw, &kept) == nil && kept.IDs != nil {
		for _, id := range kept.IDs {
			m.ids[id] = true
		}
		return m.ids
	}
	if wk.Cfg.GitEnabled && Exists(filepath.Join(wk.Cfg.Data, ".git")) {
		out := wk.RunGitFor(10*time.Minute, "log", "--format=", "--name-only", "--no-renames", "-z", "HEAD").Stdout
		for name := range strings.SplitSeq(out, "\x00") {
			name = strings.TrimSpace(name)
			if id, ok := taskFileAt(name); ok && mainTaskFile(name) {
				m.ids[strings.ToLower(id)] = true
			}
		}
	}
	kept.IDs = SortedKeys(m.ids)
	b, _ := json.Marshal(kept)
	if err := atomicfile.WriteOwnerOnly(path, string(b)+"\n"); err != nil {
		Logf("%s can't be written (%v): the past of %d tasks' files in %s/ stays closed while Zonewiki runs, and is read again next time",
			path, err, len(m.ids), TaskFilesDir)
	}
	return m.ids
}

// mayCarryTaskFiles: why the files of the task t can't go with it to the
// list name of owner to (carryTaskFiles), nil when they can or there are
// none to move: in the folder they go to, something that is no folder
// where a folder is needed, or no file where a file goes (a file system
// that is full can't be told beforehand: MendTaskFiles ends that move at
// the next start). Asked before a write moves the task, so that a refusal
// leaves it all as it was.
func (wk *Wiki) mayCarryTaskFiles(t *Task, to Owner, name string) error {
	from := TaskFilesFolder(t.Owner, t.ID)
	dest := TaskFilesFolder(to, t.ID)
	if from == dest {
		return nil
	}
	src, root := filepath.Join(wk.Cfg.Data, filepath.FromSlash(from)), filepath.Join(wk.Cfg.Data, filepath.FromSlash(dest))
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
		return RefuseAs(RefusedConflict, msgTaskFilesStay, name, in)
	}
	return nil
}

// MendTaskFiles: at start, with users, the files of each task that lie in
// another folder than its space's (a carry cut off by a kill or a full
// disk, a wiki moved into spaces/ before the files went with their tasks,
// where they lie in the main space's folder and answer no one) go to its
// space's (moveInto), and the files a new task's dialog left in the main
// space's folder to its uploader's own; each said in the log, all in one
// commit by Zonewiki. Only toward the task's own space, or the uploader's:
// a folder of no task, and one that already is where it belongs, stays.
func (wk *Wiki) MendTaskFiles() {
	if wk.Settings().Users == nil {
		return
	}
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	type move struct{ id, here, to string }
	var moves []move
	for _, folder := range wk.taskFilesFolders() {
		entries, _ := os.ReadDir(filepath.Join(wk.Cfg.Data, filepath.FromSlash(folder)))
		for _, e := range entries {
			id := e.Name()
			if !e.IsDir() || !taskFolderRE.MatchString(id) {
				continue
			}
			here := folder + "/" + id
			if to, ok := wk.taskFilesHome(id, here); ok && to != here {
				moves = append(moves, move{id, here, to})
			}
		}
	}
	var paths []string
	wk.TaskFiles.Hold() // after the tasks are found (Find reads as a reader does)
	for _, m := range moves {
		src, dest := filepath.Join(wk.Cfg.Data, filepath.FromSlash(m.here)), filepath.Join(wk.Cfg.Data, filepath.FromSlash(m.to))
		if err := moveInto(src, dest); err != nil {
			Logf("the files of the task %s lie in %s/, not in its space's folder, and can't go to %s/: %v", m.id, m.here, m.to, err)
		} else {
			Logf("the files of the task %s lay in %s/, not in its space's folder: moved to %s/", m.id, m.here, m.to)
		}
		paths = append(paths, src, dest)
	}
	wk.TaskFiles.Release()
	if len(paths) > 0 {
		if err := wk.GitCommit("", "Move tasks' files to their tasks' spaces", paths...); err != nil {
			Logf("the tasks' files moved to their spaces can't be committed: %v", err)
		}
	}
}

// taskFilesHome: where the files of the task id found at here (a folder
// of _tasks/files/) belong: its task's space's folder; for an id no task
// has, its dialog's uploader's own space's where they lie in the main
// space's folder; ok false for any other (a task deleted for good, an
// uploader's record gone): it stays.
func (wk *Wiki) taskFilesHome(id, here string) (string, bool) {
	if t := wk.TaskFiles.Find(id); t != nil && t.ID == id {
		return TaskFilesFolder(t.Owner, id), true
	}
	if by := wk.unsavedBy(id); by != "" && here == TaskFilesFolder(taskmodel.SharedOwner, id) {
		return TaskFilesFolder(taskmodel.UserOwner(by), id), true
	}
	return "", false
}

// TaskFolderElsewhere: some space's folder other than owner's holds a
// folder of the task id's files: a deleted task's of another space, a
// dialog's not saved, which a task restored or imported under that id into
// owner's space must not take up (it is skipped, as a task whose id is
// there).
func (wk *Wiki) TaskFolderElsewhere(id string, owner Owner) bool {
	mine := TaskFilesFolder(owner, id)
	for _, folder := range wk.taskFilesFolders() {
		here := folder + "/" + id
		if here == mine {
			continue
		}
		if _, err := os.Lstat(filepath.Join(wk.Cfg.Data, filepath.FromSlash(here))); !errors.Is(err, fs.ErrNotExist) {
			return true
		}
	}
	return false
}
