// A task's files on disk outside the task's space: a move whose files
// can't go along is refused before anything is written (mayCarryTaskFiles);
// and a task's files a start finds in another folder than its space's (a
// carry cut off, a wiki moved into spaces/ before the files went with their
// tasks) go to its space (MendTaskFiles). Who reads their past is
// access/taskfilespast.go's.

package tasks

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// mayCarryTaskFiles: why the files of the task t can't go with it to the
// list name of owner to (carryTaskFiles), nil when they can or there are
// none to move: in the folder they go to, something that is no folder
// where a folder is needed, or no file where a file goes (a file system
// that is full can't be told beforehand: MendTaskFiles ends that move at
// the next start). Both folders as the store lists them (Entries), and
// an empty folder at a file's place as the store's Taken finds it: files
// it can't list all of, there or here, refuse it too, never "none". Asked
// before a write moves the task, so that a refusal leaves it all as it
// was. A task whose id is no folder's name (TaskFilesFolder: stored by
// hand, or a snapshot's) keeps no files: nothing is looked at, and it may
// go (logged).
func (tk *Tasks) mayCarryTaskFiles(t *access.Task, to access.Owner, name string) error {
	l := tk.Layout()
	from, named := l.TaskFilesFolder(t.Owner, t.ID)
	dest, _ := l.TaskFilesFolder(to, t.ID)
	if !named {
		oplog.Logf("the task %q has an id no folder is named: it keeps no files to go with it", t.ID)
		return nil // nothing is looked at or moved: carryTaskFiles skips it too
	}
	if from == dest {
		return nil
	}
	ctx, files := context.Background(), tk.FileStore()
	var carried []string
	err := files.Entries(ctx, storage.Under(from), func(e storage.Entry) bool {
		carried = append(carried, strings.TrimPrefix(e.Rel, from+"/"))
		return true
	})
	there := map[string]storage.Kind{}
	if err == nil && len(carried) > 0 {
		err = files.Entries(ctx, storage.Under(dest).And(storage.In(path.Dir(dest))), func(e storage.Entry) bool {
			there[e.Rel] = e.Kind
			return true
		})
	}
	if err != nil {
		oplog.Logf("the files of the task %s can't all be looked at: %v", t.ID, err)
		return refusal.RefuseAs(refusal.RefusedConflict, msgTaskFilesUnread, name)
	}
	for _, rest := range carried {
		at := dest + "/" + rest
		// A file there stays (carryTaskFiles); an empty folder, which no
		// listing shows, lies there where a disk keeps it (FolderLies).
		kind, listed := there[at]
		if kind == storage.KindLink || folderListed(there, at) || !listed && tk.FolderLies(at) {
			return refusal.RefuseAs(refusal.RefusedConflict, msgTaskFilesStay, name, at)
		}
		// Each folder on its way: a file or a link there is no folder.
		f := dest
		for _, part := range strings.Split(rest, "/") {
			if _, ok := there[f]; ok {
				return refusal.RefuseAs(refusal.RefusedConflict, msgTaskFilesStay, name, f)
			}
			f += "/" + part
		}
	}
	return nil
}

// folderListed: the listing there holds something below at, so at is a
// folder, where a carried file can't go (mayCarryTaskFiles).
func folderListed(there map[string]storage.Kind, at string) bool {
	for rel := range there {
		if strings.HasPrefix(rel, at+"/") {
			return true
		}
	}
	return false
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
// into that landing where it then lies. A file whose folder is in another
// store than its task's and which isn't there already stays, logged: no
// move crosses stores, and one in the landing would refuse every mend. A
// file an open sequence names (openSequenceRels) stays too, logged, and
// none goes to one or away for one: a copy landed whose task is still to
// follow is no leftover, nor is an old copy still to go; the sequence's
// finish needs both. Where what is open can't be read, all stay. Only toward the task's own
// space, or the uploader's: a folder of no task, and one that already is
// where it belongs, stays; so do all of them while the task files can't
// be read (T9 of the B6.3 design: never "no task"), and a folder whose
// files can't all be listed. Before, the claims of new tasks' ids an
// earlier run left are looked at (KeepUnsaved).
func (tk *Tasks) MendTaskFiles() {
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	tk.KeepUnsaved()
	open, err := tk.openSequenceRels(anyPart)
	if err != nil {
		oplog.Logf("the tasks' files outside their spaces' folders stay there: which changes across spaces are still open can't be read: %v", err)
		return
	}
	m := taskFilesMend{files: tk.FileStore(), layout: tk.Layout(), storeOf: tk.StoreOf, open: open, taken: map[string]bool{}}
	for _, h := range tk.taskFilesHomes(tk.taskFilesFound()) {
		m.add(h)
	}
	if len(m.writes) == 0 {
		return
	}
	d, err := tk.TaskFiles.Land("", commitwords.TaskFilesMended.Say(), nil, nil, storage.Landing{Writes: m.writes, Expect: m.expect,
		Placing: func() func() {
			tk.TaskFiles.Hold()
			return tk.TaskFiles.Release
		}})
	for _, f := range d.Failed {
		oplog.Logf("a task's file can't go to %s, not in its space's folder: it stays where it lies: %v", f.Rel, f.Err)
	}
	if err != nil {
		oplog.Logf("the tasks' files outside their spaces' folders stay there: %v", err)
	}
}

// openSequenceRels: every file the open sequences name (OpenSequences)
// in the parts of takes, for MendTaskFiles (anyPart: landed and still to
// land) and CommitLeftTaskFiles (notPlaced) to leave alone; an error where they can't be listed or one can't be read:
// never "none open".
func (tk *Tasks) openSequenceRels(takes func(store.OpenPart) bool) (map[string]bool, error) {
	open, err := tk.OpenSequences()
	if err != nil {
		return nil, err
	}
	rels := map[string]bool{}
	for _, o := range open {
		if o.Unreadable {
			return nil, fmt.Errorf("the open sequence %s can't be read", o.ID)
		}
		for _, p := range o.Parts {
			if !takes(p) {
				continue
			}
			for _, rel := range p.Rels {
				rels[rel] = true
			}
		}
	}
	return rels, nil
}

// anyPart: every part of an open sequence (openSequenceRels).
func anyPart(store.OpenPart) bool { return true }

// notPlaced: p isn't in place: its files may be half of a change
// (openSequenceRels).
func notPlaced(p store.OpenPart) bool { return !p.Placed() }

// taskFilesAt: the files of the task id that lie in here (a folder of
// _tasks/files/), and where they belong (taskFilesHome; "" not known yet).
type taskFilesAt struct {
	id, here, to string
	entries      []storage.Entry
}

// taskFilesFound: the folders of tasks' files in every space's folder,
// each with what lies in it, listed through the store; a folder of tasks'
// files that can't all be listed is left out, logged (its files stay).
func (tk *Tasks) taskFilesFound() []*taskFilesAt {
	folders, err := tk.TaskFilesFolders()
	if err != nil { // mended at a later start: what was listed is mended now
		oplog.Logf("the tasks' files outside their spaces' folders aren't all looked for: %v", err)
	}
	var found []*taskFilesAt
	for _, folder := range folders {
		at := map[string]*taskFilesAt{}
		var in []*taskFilesAt
		err := tk.FileStore().Entries(context.Background(), storage.Under(folder), func(e storage.Entry) bool {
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
func (tk *Tasks) taskFilesHomes(found []*taskFilesAt) []*taskFilesAt {
	ids := make([]string, len(found))
	for i, f := range found {
		ids[i] = f.id
	}
	tasks, err := tk.TaskFiles.FindEachStrict(ids)
	if err != nil {
		oplog.Logf("the tasks' files outside their spaces' folders stay there: the task files can't be read: %v", err)
		return nil
	}
	var homes []*taskFilesAt
	for _, f := range found {
		if to, ok := tk.taskFilesHome(f.id, f.here, tasks[f.id]); ok && to != f.here {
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
// an uploader's record gone or not to be read): it stays.
func (tk *Tasks) taskFilesHome(id, here string, t *access.Task) (string, bool) {
	l := tk.Layout()
	if t != nil && t.ID == id {
		return l.TaskFilesFolder(t.Owner, id)
	}
	shared, named := l.TaskFilesFolder(taskmodel.SharedOwner(), id)
	if by, _ := tk.UnsavedBy(id); by != "" && named && here == shared {
		return l.TaskFilesFolder(taskmodel.UserOwner(by), id)
	}
	return "", false
}

// taskFilesMend: MendTaskFiles' landing as it is planned: its writes and
// expects, and the rels its moves take (taken).
type taskFilesMend struct {
	files  storage.Files
	layout place.StoreLayout
	// storeOf: the store a rel is kept in (store.Store.StoreOf)
	storeOf func(rel string) (storage.StoreKey, string, bool)
	writes  []storage.Write
	expect  []storage.Expect
	open    map[string]bool // the rels an open sequence names (openSequenceRels)
	taken   map[string]bool
}

// add: the files of h go to h.to: each upload a move to its name there,
// or, a file being there already, to the first free name beside it
// (report-2.txt, report-3.txt …), or taken away where one there holds the
// same bytes; what is no upload (a link, a file beside _assets), what
// can't be looked at or compared and what an open sequence names stays,
// logged.
func (m *taskFilesMend) add(h *taskFilesAt) {
	var stays []string
	for _, e := range h.entries {
		name, ok := m.layout.UploadIn(e.Rel, pagefiles.UploadFolderPart)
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
// stays: what is there can't be looked at or compared, or an open
// sequence names e or what is there.
func (m *taskFilesMend) addOne(e storage.Entry, to string) bool {
	ext := pagefiles.Suffix(path.Base(to))
	stem := strings.TrimSuffix(to, ext)
	for n := 1; ; n++ {
		at := to
		if n > 1 {
			at = stem + "-" + strconv.Itoa(n) + ext
		}
		if m.open[e.Rel] || m.open[at] {
			return false // the sequence's finish needs both as they are
		}
		if m.taken[at] {
			continue
		}
		_, err := m.files.Stat(context.Background(), at)
		if errors.Is(err, storage.ErrNotExist) {
			if !m.sameStore(e.Rel, at) {
				return false // no move crosses stores: it stays, the other mends land
			}
			m.taken[at] = true
			m.writes = append(m.writes, storage.Write{Rel: at, From: e.Rel, MayFail: true})
			return true
		}
		if err != nil {
			return false
		}
		same, err := shared.SameUploadBytes(m.files, e.Rel, at)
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

// sameStore: the rels from and at lie in one store (storeOf); a rel in
// no store is never in one with a rel in one.
func (m *taskFilesMend) sameStore(from, at string) bool {
	key, _, ok := m.storeOf(from)
	into, _, intoOK := m.storeOf(at)
	return key == into && ok == intoOK
}

// TaskFolderElsewhere: some space's folder other than owner's holds a
// folder of the task id's files: a deleted task's of another space, a
// dialog's not saved, which a task restored or imported under that id into
// owner's space must not take up (it is skipped, as a task whose id is
// there). Owner's own folder never does; anything the store lists in it
// does, and so does a folder it can't list all of. An id that is no
// folder's name (TaskFilesFolder; a snapshot's "_note1") takes up none:
// nothing is looked at, and its task is put back without files.
func (tk *Tasks) TaskFolderElsewhere(id string, owner access.Owner) bool {
	mine, named := tk.Layout().TaskFilesFolder(owner, id)
	if !named {
		return false // no folder is its: it takes none up (and KeptFolder gives it no files)
	}
	folders, err := tk.TaskFilesFolders()
	if err != nil {
		return true // which folders hold it can't be told
	}
	for _, folder := range folders {
		here := folder + "/" + id
		if here == mine {
			continue
		}
		held := false
		err := tk.FileStore().Entries(context.Background(), storage.Under(here), func(storage.Entry) bool {
			held = true
			return false
		})
		if held || err != nil {
			return true
		}
	}
	return false
}
