// A task's files on disk outside the task's space: a move whose files
// can't go along is refused before anything is written (MayCarryTaskFiles);
// and a task's files a start finds in another folder than its space's (a
// carry cut off, a wiki moved into spaces/ before the files went with their
// tasks) go to its space (MendTaskFiles). Who reads their past is
// access/taskfilespast.go's.

package content

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// MayCarryTaskFiles: why the files of the task t can't go with it to the
// list name of owner to (carryTaskFiles), nil when they can or there are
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

// MendTaskFiles: at start, the files of each task that lie in
// another folder than its space's (a carry cut off by a kill or a full
// disk, a wiki moved into spaces/ before the files went with their tasks,
// where they lie in the main space's folder and answer no one) go to its
// space's, and the files a new task's dialog left in the main space's
// folder to its uploader's own; each said in the log, all in one landing
// by Zonewiki, each upload a move (Write.From, MayFail: one that fails
// stays, logged). Where the folder they go to has a file of the same name
// (an upload since, which may be newer), that one stays and the leftover
// goes beside it under a free name, unless it holds the same bytes, when
// it just goes (taskFilesMend.add): no file leaves the disk without going
// into that landing where it then lies. Only toward the task's own
// space, or the uploader's: a folder of no task, and one that already is
// where it belongs, stays; so do all of them while the task files can't
// be read (T9 of the B6.3 design: never "no task"), and a folder whose
// files can't all be listed.
func (cn *Content) MendTaskFiles() {
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	m := taskFilesMend{files: cn.FileStore(), taken: map[string]bool{}}
	for _, h := range cn.taskFilesHomes(cn.taskFilesFound()) {
		m.add(h)
	}
	if len(m.writes) == 0 {
		return
	}
	d, err := cn.TaskFiles.Land("", commitwords.TaskFilesMended.Say(), nil, storage.Landing{Writes: m.writes, Expect: m.expect,
		Placing: func() func() {
			cn.TaskFiles.Hold()
			return cn.TaskFiles.Release
		}})
	for _, f := range d.Failed {
		oplog.Logf("a task's file can't go to %s, not in its space's folder: it stays where it lies: %v", f.Rel, f.Err)
	}
	if err != nil {
		oplog.Logf("the tasks' files outside their spaces' folders stay there: %v", err)
	}
}

// taskFilesAt: the files of the task id that lie in here (a folder of
// _tasks/files/), and where they belong (taskFilesHome; "" not known yet).
type taskFilesAt struct {
	id, here, to string
	entries      []storage.Entry
}

// taskFilesFound: the folders of tasks' files in every space's folder,
// each with what lies in it, listed through the store; a folder of tasks'
// files that can't all be listed is left out, logged (its files stay).
func (cn *Content) taskFilesFound() []*taskFilesAt {
	folders, err := cn.TaskFilesFolders()
	if err != nil { // mended at a later start: what was listed is mended now
		oplog.Logf("the tasks' files outside their spaces' folders aren't all looked for: %v", err)
	}
	var found []*taskFilesAt
	for _, folder := range folders {
		at := map[string]*taskFilesAt{}
		var in []*taskFilesAt
		err := cn.FileStore().Entries(context.Background(), storage.Under(folder), func(e storage.Entry) bool {
			id, _, _ := strings.Cut(strings.TrimPrefix(e.Rel, folder+"/"), "/")
			if !place.TaskFolderRE.MatchString(id) {
				return true
			}
			if at[id] == nil {
				at[id] = &taskFilesAt{id: id, here: folder + "/" + id}
				in = append(in, at[id])
			}
			at[id].entries = append(at[id].entries, e)
			return true
		})
		if err != nil {
			oplog.Logf("the tasks' files in %s/ can't all be listed: they stay where they are: %v", folder, err)
			continue
		}
		found = append(found, in...)
	}
	return found
}

// taskFilesHomes: of found, those whose files lie elsewhere than where
// they belong (taskFilesHome), their to set. None while the task files
// can't be read: which tasks there are can't be told (T9), logged.
func (cn *Content) taskFilesHomes(found []*taskFilesAt) []*taskFilesAt {
	ids := make([]string, len(found))
	for i, f := range found {
		ids[i] = f.id
	}
	tasks, err := cn.TaskFiles.FindEachStrict(ids)
	if err != nil {
		oplog.Logf("the tasks' files outside their spaces' folders stay there: the task files can't be read: %v", err)
		return nil
	}
	var homes []*taskFilesAt
	for _, f := range found {
		if to, ok := cn.taskFilesHome(f.id, f.here, tasks[f.id]); ok && to != f.here {
			f.to = to
			homes = append(homes, f)
		}
	}
	return homes
}

// taskFilesHome: where the files of the task id found at here (a folder
// of _tasks/files/) belong: its task's (t) space's folder; for an id no
// task has, its dialog's uploader's own space's where they lie in the
// main space's folder; ok false for any other (a task deleted for good,
// an uploader's record gone): it stays.
func (cn *Content) taskFilesHome(id, here string, t *access.Task) (string, bool) {
	if t != nil && t.ID == id {
		return place.TaskFilesFolder(t.Owner, id), true
	}
	if by := cn.UnsavedBy(id); by != "" && here == place.TaskFilesFolder(taskmodel.SharedOwner, id) {
		return place.TaskFilesFolder(taskmodel.UserOwner(by), id), true
	}
	return "", false
}

// taskFilesMend: MendTaskFiles' landing as it is planned: its writes and
// expects, and the rels its moves take (taken).
type taskFilesMend struct {
	files  storage.Files
	writes []storage.Write
	expect []storage.Expect
	taken  map[string]bool
}

// add: the files of h go to h.to: each upload a move to its name there,
// or, a file being there already, to the first free name beside it
// (report-2.txt, report-3.txt …), or taken away where one there holds the
// same bytes; what is no upload (a link, a file beside _assets) and what
// can't be looked at or compared stays, logged.
func (m *taskFilesMend) add(h *taskFilesAt) {
	var stays []string
	for _, e := range h.entries {
		name, ok := place.UploadIn(e.Rel, pagefiles.UploadFolderPart)
		if e.Kind == storage.KindLink || !ok || !pagefiles.UploadNamed(name) || !m.addOne(e, h.to+strings.TrimPrefix(e.Rel, h.here)) {
			stays = append(stays, e.Rel)
		}
	}
	if len(stays) > 0 {
		oplog.Logf("the files of the task %s lie in %s/, not in its space's folder, and these can't go to %s/: %v", h.id, h.here, h.to, stays)
	}
	if len(stays) < len(h.entries) {
		oplog.Logf("the files of the task %s lay in %s/, not in its space's folder: moved to %s/", h.id, h.here, h.to)
	}
}

// addOne: the file e goes to to, or beside it (add); false where it
// stays: what is there can't be looked at or compared.
func (m *taskFilesMend) addOne(e storage.Entry, to string) bool {
	ext := pagefiles.Suffix(path.Base(to))
	stem := strings.TrimSuffix(to, ext)
	for n := 1; ; n++ {
		at := to
		if n > 1 {
			at = stem + "-" + strconv.Itoa(n) + ext
		}
		if m.taken[at] {
			continue
		}
		_, err := m.files.Stat(context.Background(), at)
		if errors.Is(err, storage.ErrNotExist) {
			m.taken[at] = true
			m.writes = append(m.writes, storage.Write{Rel: at, From: e.Rel, MayFail: true})
			return true
		}
		if err != nil {
			return false
		}
		same, err := sameUploadBytes(m.files, e.Rel, at)
		if err != nil {
			return false
		}
		if same {
			m.writes = append(m.writes, storage.Write{Rel: e.Rel, MayFail: true})
			m.expect = append(m.expect, storage.Expect{Rel: e.Rel, At: e.At})
			return true
		}
	}
}

// TaskFolderElsewhere: some space's folder other than owner's holds a
// folder of the task id's files: a deleted task's of another space, a
// dialog's not saved, which a task restored or imported under that id into
// owner's space must not take up (it is skipped, as a task whose id is
// there). Owner's own folder never does; a folder that can't be listed
// counts as holding one.
func (cn *Content) TaskFolderElsewhere(id string, owner access.Owner) bool {
	mine := place.TaskFilesFolder(owner, id)
	folders, err := cn.TaskFilesFolders()
	if err != nil {
		return true // which folders hold it can't be told
	}
	for _, folder := range folders {
		here := folder + "/" + id
		if here == mine {
			continue
		}
		if _, err := os.Lstat(filepath.Join(cn.Cfg.Data, filepath.FromSlash(here))); !errors.Is(err, fs.ErrNotExist) {
			return true
		}
	}
	return false
}
