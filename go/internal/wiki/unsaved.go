// The unsaved folders' records: whose a task's folder is before any task
// has its id (a new task's dialog's files), kept in
// .zone/unsaved-files.json (the field unsavedFiles).

package wiki

import (
	"encoding/json"
	"os"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
)

// loadUnsaved: the records, read once for a wiki's folder (unsavedFiles
// locked). A file that can't be read is no records: the folders are no
// one's.
func (wk *Wiki) loadUnsaved() {
	path := wk.StatePath("unsaved-files.json")
	if wk.unsavedFiles.by != nil && wk.unsavedFiles.path == path {
		return
	}
	wk.unsavedFiles.path, wk.unsavedFiles.by = path, map[string]pagefiles.UnsavedFile{}
	if raw, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(raw, &wk.unsavedFiles.by) != nil || wk.unsavedFiles.by == nil {
			wk.unsavedFiles.by = map[string]pagefiles.UnsavedFile{}
		}
	}
}

// unsavedRecord: the record of the folder of the task id (unsavedFiles
// locked), ok false when there is none or it is too old.
func (wk *Wiki) unsavedRecord(id string) (pagefiles.UnsavedFile, bool) {
	u, ok := wk.unsavedFiles.by[id]
	if at, err := time.ParseInLocation("2006-01-02T15:04", u.At, wk.Zone()); !ok || err != nil || wk.Now().Sub(at) > pagefiles.UnsavedKept {
		return pagefiles.UnsavedFile{}, false
	}
	return u, true
}

// unsavedBy: who put the first file in the folder of the task id while no
// task had it, "" for none (also once a task was made with it).
func (wk *Wiki) unsavedBy(id string) string {
	wk.unsavedFiles.Lock()
	defer wk.unsavedFiles.Unlock()
	wk.loadUnsaved()
	u, _ := wk.unsavedRecord(id)
	return u.By
}

// writeUnsaved writes the records, those too old left out (unsavedFiles
// locked).
func (wk *Wiki) writeUnsaved() error {
	for id := range wk.unsavedFiles.by {
		if _, ok := wk.unsavedRecord(id); !ok {
			delete(wk.unsavedFiles.by, id)
		}
	}
	text, err := json.MarshalIndent(wk.unsavedFiles.by, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.WriteDurable(wk.unsavedFiles.path, string(text)+"\n", 0o600) // users' names and their tasks' ids
}

// ClaimUnsaved: user puts the first file in the folder of the task id,
// which no task has (in any case of the id: Find) and nothing is in yet
// (also as the file system spells it), and which nobody claimed: it is
// theirs from now on, until a task has the id. False for anything else: a
// task's folder (seesTaskFiles answers for it), another's, or one with
// files and no record in any space's folder (a task deleted for good, a
// record forgotten), and
// for an asker that may keep no such folder (keepsUnsaved).
func (wk *Wiki) ClaimUnsaved(user Asker, id string) bool {
	if !wk.keepsUnsaved(user) || wk.TaskFiles.Find(id) != nil {
		return false
	}
	wk.unsavedFiles.Lock()
	defer wk.unsavedFiles.Unlock()
	wk.loadUnsaved()
	if _, ok := wk.unsavedRecord(id); ok {
		return false
	}
	if wk.taskFolderAnywhere(id) {
		return false
	}
	wk.unsavedFiles.by[id] = pagefiles.UnsavedFile{By: user.Name, At: wk.Now().Format("2006-01-02T15:04")}
	if err := wk.writeUnsaved(); err != nil {
		oplog.Logf("%s: %v", wk.unsavedFiles.path, err)
		delete(wk.unsavedFiles.by, id)
		return false
	}
	return true
}

// dropUnsaved: a task has the id now: its files are its readers'.
func (wk *Wiki) dropUnsaved(id string) {
	wk.unsavedFiles.Lock()
	defer wk.unsavedFiles.Unlock()
	wk.loadUnsaved()
	if _, ok := wk.unsavedFiles.by[id]; !ok {
		return
	}
	delete(wk.unsavedFiles.by, id)
	if err := wk.writeUnsaved(); err != nil {
		oplog.Logf("%s: %v", wk.unsavedFiles.path, err)
	}
}
