// The unsaved folders' records: whose a task's folder is before any task
// has its id (a new task's dialog's files), kept in
// .zone/unsaved-files.json (the field unsavedFiles).

package access

import (
	"encoding/json"
	"os"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
)

// LoadUnsaved: the records, read once for a wiki's folder (unsavedFiles
// locked). A file that can't be read is no records: the folders are no
// one's.
func (ac *Access) LoadUnsaved() {
	path := ac.StatePath("unsaved-files.json")
	if ac.UnsavedFiles.by != nil && ac.UnsavedFiles.path == path {
		return
	}
	ac.UnsavedFiles.path, ac.UnsavedFiles.by = path, map[string]pagefiles.UnsavedFile{}
	if raw, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(raw, &ac.UnsavedFiles.by) != nil || ac.UnsavedFiles.by == nil {
			ac.UnsavedFiles.by = map[string]pagefiles.UnsavedFile{}
		}
	}
}

// unsavedRecord: the record of the folder of the task id (unsavedFiles
// locked), ok false when there is none or it is too old.
func (ac *Access) unsavedRecord(id string) (pagefiles.UnsavedFile, bool) {
	u, ok := ac.UnsavedFiles.by[id]
	if at, err := time.ParseInLocation("2006-01-02T15:04", u.At, ac.Zone()); !ok || err != nil || ac.Now().Sub(at) > pagefiles.UnsavedKept {
		return pagefiles.UnsavedFile{}, false
	}
	return u, true
}

// UnsavedBy: who put the first file in the folder of the task id while no
// task had it, "" for none (also once a task was made with it).
func (ac *Access) UnsavedBy(id string) string {
	ac.UnsavedFiles.Lock()
	defer ac.UnsavedFiles.Unlock()
	ac.LoadUnsaved()
	u, _ := ac.unsavedRecord(id)
	return u.By
}

// WriteUnsaved writes the records, those too old left out (unsavedFiles
// locked).
func (ac *Access) WriteUnsaved() error {
	for id := range ac.UnsavedFiles.by {
		if _, ok := ac.unsavedRecord(id); !ok {
			delete(ac.UnsavedFiles.by, id)
		}
	}
	text, err := json.MarshalIndent(ac.UnsavedFiles.by, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.WriteDurable(ac.UnsavedFiles.path, string(text)+"\n", 0o600) // users' names and their tasks' ids
}

// ClaimUnsaved: user puts the first file in the folder of the task id,
// which no task has (in any case of the id: Find) and nothing is in yet
// (also as the file system spells it), and which nobody claimed: it is
// theirs from now on, until a task has the id. False for anything else: a
// task's folder (SeesTaskFiles answers for it), another's, or one with
// files and no record in any space's folder (a task deleted for good, a
// record forgotten), and
// for an asker that may keep no such folder (keepsUnsaved). Where a task
// file can't be read (FindStrict's error) a task may have the id: false.
func (ac *Access) ClaimUnsaved(user Asker, id string) bool {
	if !ac.KeepsUnsaved(user) {
		return false
	}
	if t, err := ac.TaskFiles.FindStrict(id); t != nil || err != nil {
		return false
	}
	ac.UnsavedFiles.Lock()
	defer ac.UnsavedFiles.Unlock()
	ac.LoadUnsaved()
	if _, ok := ac.unsavedRecord(id); ok {
		return false
	}
	if ac.TaskFolderAnywhere(id) {
		return false
	}
	ac.UnsavedFiles.by[id] = pagefiles.UnsavedFile{By: user.Name, At: ac.Now().Format("2006-01-02T15:04")}
	if err := ac.WriteUnsaved(); err != nil {
		oplog.Logf("%s: %v", ac.UnsavedFiles.path, err)
		delete(ac.UnsavedFiles.by, id)
		return false
	}
	return true
}

// DropUnsaved: a task has the id now: its files are its readers'.
func (ac *Access) DropUnsaved(id string) {
	ac.UnsavedFiles.Lock()
	defer ac.UnsavedFiles.Unlock()
	ac.LoadUnsaved()
	if _, ok := ac.UnsavedFiles.by[id]; !ok {
		return
	}
	delete(ac.UnsavedFiles.by, id)
	if err := ac.WriteUnsaved(); err != nil {
		oplog.Logf("%s: %v", ac.UnsavedFiles.path, err)
	}
}
