// What a start does over the task files: what an earlier run left
// uncommitted, committed, and the closed tasks of a month that ended filed
// (What a start does in docs/spec/tasks.md).

package tasks

import (
	"context"
	"maps"
	"path/filepath"
	"slices"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagedisk"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// SetUpTasks: what a start does over the task files: the closed tasks of a
// month that ended filed in its archive (ArchiveOldClosed), of the owners
// where some wait for it (Unfiled), so that no start reads the archives of
// the wiki's years for nothing. A file edited by hand stays as it lies until
// a write of its tasks.
func (tk *Tasks) SetUpTasks() {
	due := slices.DeleteFunc(tk.filedOwners(), func(o access.Owner) bool { return !tk.TaskFiles.Unfiled(o) })
	if err := tk.TaskFiles.ArchiveOldClosed(due, commitwords.TasksArchived.Say()); err != nil { // a landing per store
		oplog.Logf("Some task files couldn't be read to file them (the next start tries again): %v", err)
	}
}

// CommitLeftTaskFiles: the task files and lists.json an earlier run left uncommitted (a
// kill between a write and its commit) committed at the start, in one
// commit per store in Zonewiki's name (LandTaskDrafts with ""): who wrote
// them was in that run's memory only (the draft notes), and left for
// later the next task write's commit would take them in under its own
// writer's name; a lists.json (a list's rename cut off after it) no task
// write would take in at all. Pages and a task's files stay as they are.
// Without git it does nothing; where git can't say what is uncommitted in
// a store it logs that and commits nothing there (the leftover then stays
// for the next task write's commit, as before this step); one store's
// failure stops no other's. Never a file of an open sequence's part that
// may still land (OpenSequenceRels): FinishSequences ran before and couldn't
// land it, and committed alone it would be half of a change; one of a part left
// is committed as it lies, a moved task's old copy edited by hand with it, which
// a later write drops (taskfiles' keepOldCopies). Where the open ones can't be
// read it logs that and commits nothing. Before the start's other landings of task
// files (MakeReady), so none takes a leftover into its own commit.
func (tk *Tasks) CommitLeftTaskFiles() {
	if !tk.Cfg.Caps.History {
		return
	}
	byStore := map[storage.StoreKey][]string{}
	for _, dir := range tk.taskDirs() {
		if key, _, err := tk.HistoryOfRel(dir); err == nil && tk.hasHistory(key) {
			byStore[key] = append(byStore[key], dir)
		}
	}
	if len(byStore) == 0 {
		return
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	open, err := tk.OpenSequenceRels()
	if err != nil {
		oplog.Logf("The task files not committed before stay so: which changes across spaces are still open can't be read: %v", err)
		return
	}
	keys := slices.Sorted(maps.Keys(byStore))
	left := make([][]storage.Unversioned, len(keys))
	errs := store.SideBySide(len(keys), func(i int) (err error) { // asked side by side, landed one after another
		left[i], err = tk.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Under(byStore[keys[i]]...)})
		return err
	})
	for i, err := range errs {
		if err != nil {
			oplog.Logf("The task files not committed before couldn't be listed, so none is committed now: %v", err)
			continue
		}
		tk.commitLeft(left[i], open)
	}
}

// commitLeft: the task files and lists among files, one store's that aren't
// committed, in one landing there, but the rels in open; under TaskFiles' lock.
func (tk *Tasks) commitLeft(files []storage.Unversioned, open map[string]bool) {
	var paths []string
	for _, f := range files {
		_, tasks := tk.TaskFiles.FileOwner(f.Rel)
		if _, lists := tk.TaskFiles.ListsOwner(f.Rel); (tasks || lists) && !open[f.Rel] {
			paths = append(paths, filepath.Join(tk.Cfg.Data, filepath.FromSlash(f.Rel)))
		}
	}
	if len(paths) > 0 {
		tk.LandTaskDrafts(map[string][]string{"": paths}, false) // its errors logged: the start goes on
	}
}

// hasHistory: the wiki keeps a history and the store key has its
// repository yet (store.NoRepository; false where that can't be told);
// a store that keeps the wiki whole (KeptWhole: SQLite) has no repository
// to lack, its history being its own.
func (tk *Tasks) hasHistory(key storage.StoreKey) bool {
	if !tk.Cfg.Caps.History || tk.KeptWhole() {
		return tk.Cfg.Caps.History
	}
	none, err := tk.NoRepository(key)
	return !none && err == nil
}

// filedOwners: the owners whose task files a start files (EveryOwner):
// not an ended space's, whose lists are closed until it is restored, nor
// one whose space's file can't be read (TasksClosed).
func (tk *Tasks) filedOwners() []access.Owner {
	s := tk.Settings()
	return slices.DeleteFunc(tk.TaskFiles.EveryOwner(), func(o access.Owner) bool { return s.TasksClosed(tk.OwnerPlace(o)) })
}

// taskDirs: the folders of the task files, as git names them: the wiki's
// and each user's that is there. Every one where one store keeps the
// wiki whole (KeptWhole: SQLite): none is on the disk, and none left out
// for that must be taken for committed.
func (tk *Tasks) taskDirs() []string {
	var dirs []string
	for _, o := range tk.TaskFiles.EveryOwner() {
		if dir := tk.TaskFiles.Dir(o); tk.KeptWhole() || pagedisk.IsDir(dir) {
			if rel, ok := tk.WikiRel(dir); ok {
				dirs = append(dirs, rel)
			}
		}
	}
	return dirs
}
