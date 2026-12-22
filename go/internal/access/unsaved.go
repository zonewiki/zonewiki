// The unsaved folders' records: whose a task's folder is before any task
// has its id (a new task's dialog's files), kept in
// .zone/unsaved-files.json (the field unsavedFiles).

package access

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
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
	ac.UnsavedFiles.path, ac.UnsavedFiles.by, ac.UnsavedFiles.free = path, map[string]pagefiles.UnsavedFile{}, map[string]bool{}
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
// which no task has, a closed private space's neither (in any case of the
// id: taskfiles' IDTaken), and nothing is in yet (also as the file system
// spells it), and which nobody claimed: it is
// theirs from now on, until a task has the id. False for anything else: a
// task's folder (SeesTaskFiles answers for it), another's, or one with
// files and no record in any space's folder (a task deleted for good, a
// record forgotten), and
// for an asker that may keep no such folder (keepsUnsaved). Where a task
// file can't be read (IDTaken's error) a task may have the id: false.
// The tasks are asked again once the claim is kept: one landed meanwhile is
// found there, one landed later ends the claim (DropUnsaved).
func (ac *Access) ClaimUnsaved(user Asker, id string) bool {
	if !ac.KeepsUnsaved(user) {
		return false
	}
	if taken, err := ac.TaskFiles.IDTaken(id); taken || err != nil || !ac.keepClaim(user, id) {
		return false
	}
	if taken, err := ac.TaskFiles.IDTaken(id); taken || err != nil {
		ac.DropUnsaved(map[string]bool{strings.ToLower(id): true})
		return false
	}
	return true
}

// keepClaim: ClaimUnsaved's record written, false where the id has one, or
// files, or it can't be.
func (ac *Access) keepClaim(user Asker, id string) bool {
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
	ac.UnsavedFiles.free[id] = true
	return true
}

// DropUnsaved: tasks have the ids now (in lower case; a claim of one in
// any case): their files are their readers', and the claims end. Told by
// every landing of task files (taskfiles.Store.Filed). Where the records
// can't be written the claims have ended all the same while Zonewiki runs;
// the next write of them, or the next start (KeepUnsaved), takes them out
// of the file.
func (ac *Access) DropUnsaved(ids map[string]bool) {
	ac.UnsavedFiles.Lock()
	defer ac.UnsavedFiles.Unlock()
	ac.LoadUnsaved()
	ended := false
	for id := range ac.UnsavedFiles.by {
		if ids[strings.ToLower(id)] {
			delete(ac.UnsavedFiles.by, id)
			delete(ac.UnsavedFiles.free, id)
			ended = true
		}
	}
	if !ended {
		return
	}
	if err := ac.WriteUnsaved(); err != nil {
		oplog.Logf("%s: the claim of an id a task has now stays in it until the next write or start: %v", ac.UnsavedFiles.path, err)
	}
}

// KeepUnsaved: the claims an earlier run left, at the start (MendTaskFiles),
// under the task files' lock: one whose id a task has ends (Zonewiki
// stopped between the task's landing and DropUnsaved). The others are known
// to be free (OwnUnsaved) where every task could be read; else they keep
// their files as their uploader's, and no more.
func (ac *Access) KeepUnsaved() {
	ac.UnsavedFiles.Lock()
	ac.LoadUnsaved()
	ids := slices.Collect(maps.Keys(ac.UnsavedFiles.by))
	ac.UnsavedFiles.Unlock()
	if len(ids) == 0 {
		return
	}
	taken, unread := ac.TaskFiles.TakenLocked(ids)
	ended := map[string]bool{}
	for id := range taken {
		ended[strings.ToLower(id)] = true
	}
	ac.DropUnsaved(ended)
	if unread != nil {
		oplog.Logf("whether a task has the id of a new task's files uploaded before the start can't be told: %v", unread)
		return
	}
	ac.UnsavedFiles.Lock()
	defer ac.UnsavedFiles.Unlock()
	for id := range ac.UnsavedFiles.by {
		ac.UnsavedFiles.free[id] = true
	}
}
