// What a start does over every task file (filed by month and list, in
// Zonewiki's format, a shared task in no list put into #general), and the
// mark that lets later starts leave it out (Storage in docs/spec/tasks.md).

package tasks

import (
	"context"
	"errors"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagedisk"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// SetUpTasks: what a start does over the task files: closed tasks filed by
// month, tasks filed by list and files written in Zonewiki's format
// (ArchiveOldClosed), and a shared task in no list given the list
// "general" (FileInGeneral). A folder or file that can't be read leaves
// the mark unwritten, so the next start reads them all again. All of that reads and encodes every task
// of the wiki's years, so it is done when something may need it, not at
// every start: when the task files are as a start left them (tasksUnchecked)
// only what a month's end leaves to file is done (TaskFiles.Unfiled). It
// is told per store: the owners whose task files lie in a store a start
// didn't leave them so are read, the others not.
func (tk *Tasks) SetUpTasks() {
	owners := tk.filedOwners()
	unchecked := tk.tasksUnchecked()
	reread := tk.ownersIn(owners, unchecked)
	ok := true
	if tk.TaskFiles.Unfiled(owners) {
		reread = owners
	}
	if err := tk.TaskFiles.ArchiveOldClosed(reread, commitwords.TaskFilesRewritten.Say(), commitwords.TasksArchived.Say()); err != nil { // a landing per store
		ok = false
		oplog.Logf("Some task files couldn't be read to file them (the next start tries again): %v", err)
	}
	if len(tk.ownersIn([]access.Owner{taskmodel.SharedOwner()}, unchecked)) > 0 {
		if err := tk.FileInGeneral(); err != nil {
			ok = false
			oplog.Logf("The shared tasks without a list couldn't be given the list #%s (the next start tries again): %v", tasksyntax.GeneralListName, err)
		}
	}
	tk.markTasksChecked(ok, owners)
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

// ownersIn: those of owners whose task files lie in a store of unchecked,
// or in one that can't be told.
func (tk *Tasks) ownersIn(owners []access.Owner, unchecked map[storage.StoreKey]bool) []access.Owner {
	if len(unchecked) == 0 {
		return nil
	}
	var out []access.Owner
	for _, o := range owners {
		if key, err := tk.TaskFiles.OwnerStore(o); err != nil || unchecked[key] {
			out = append(out, o)
		}
	}
	return out
}

// filedOwners: the owners whose task files a start files (EveryOwner):
// not an ended space's, whose lists are closed until it is restored, nor
// one whose space's file can't be read (TasksClosed).
func (tk *Tasks) filedOwners() []access.Owner {
	s := tk.Settings()
	return slices.DeleteFunc(tk.TaskFiles.EveryOwner(), func(o access.Owner) bool { return s.TasksClosed(tk.OwnerPlace(o)) })
}

// FileInGeneral: a shared task is always in a list. One in none (a wiki
// from before its first user, a file edited by hand) goes to the shared
// list "general" (or the one whose name looks the same,
// tasksyntax.GeneralIn), made for it, and is filed in its folder, in one
// commit by Zonewiki. A task file that can't be read stops it before
// anything is written. Asked at a start whose mark doesn't match
// (SetUpTasks), and by the naming, before the first users are in effect.
func (tk *Tasks) FileInGeneral() error {
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	all, err := tk.TaskFiles.Files([]access.Owner{taskmodel.SharedOwner()})
	if err != nil {
		return UnlistedTaskFiles(err)
	}
	strays := 0
	for _, f := range all {
		tasks, err := tk.TaskFiles.ReadStrict(f.Path)
		if err != nil {
			return errors.New(f.Path + ": " + err.Error())
		}
		for _, t := range tasks {
			if t.List == "" {
				strays++
			}
		}
	}
	if strays == 0 {
		return nil
	}
	shared, err := tk.TaskFiles.ReadListsStrict(taskmodel.SharedOwner())
	if err != nil {
		return err
	}
	general, made := tasksyntax.GeneralIn(shared)
	var written []string
	if made {
		if written, err = tk.TaskFiles.WriteListsOf(taskmodel.SharedOwner(), shared); err != nil {
			return err
		}
	}
	oplog.Logf("lists: %s in #%s", history.Counted(strays, "shared task without a list is",
		"shared tasks without a list are"), general)
	// The strays put in #general as the landing that files them reads them:
	// the registry, the tasks and their files in one (FileMendedLocked).
	err = tk.TaskFiles.FileMendedLocked(access.Asker{}, commitwords.GeneralFilled.Say(general),
		[]access.Owner{taskmodel.SharedOwner()}, func(t *access.Task) {
			if t.List == "" {
				t.List = general
			}
		}, written...)
	if errors.Is(err, storage.ErrNotCommitted) {
		return pagefiles.NotCommitted(err)
	}
	return err
}

// TasksCheckedPath: the mark that the task files are as a start of this
// Zonewiki leaves them, in Zonewiki's folder of the wiki (out of git).
func (tk *Tasks) TasksCheckedPath() string { return tk.StatePath("tasks-checked") }

// TasksCheckedMark: what the mark says: the layout a start leaves (2: each
// list's tasks in its folder), that a shared task is always in a list,
// which a start sees to ("users=true": what it said when that was so only
// in a wiki with users, so a mark left before the wiki had them doesn't
// match), and the commit each store's repository was at: a line for
// each store, sorted by key, naming its version by the whole token
// (version form D: a bare id for the store "", so a wiki kept whole has
// today's one line).
func TasksCheckedMark(heads map[storage.StoreKey]storage.Version) string {
	var b strings.Builder
	for _, key := range slices.Sorted(maps.Keys(heads)) {
		b.WriteString(tasksCheckedLine + storage.VersionAt{Store: key, ID: heads[key]}.String() + "\n")
	}
	return b.String()
}

// tasksCheckedLine: the start of each line of the mark, before the
// version.
const tasksCheckedLine = "2 users=true head="

// TasksMarkHeads: the commit each store's line of the mark names; a line
// not of the mark's form names none.
func TasksMarkHeads(mark string) map[storage.StoreKey]storage.Version {
	heads := map[storage.StoreKey]storage.Version{}
	for line := range strings.Lines(mark) {
		token, found := strings.CutPrefix(strings.TrimSpace(line), strings.TrimSpace(tasksCheckedLine))
		if v, ok := storage.ParseVersionAt(token); found && ok {
			heads[v.Store] = v.ID
		}
	}
	return heads
}

// taskDirs: the folders of the task files, as git names them: the wiki's
// and each user's that is there. Every one where one store keeps the
// wiki whole (KeptWhole: SQLite): none is on the disk, and none left out
// for that must be taken for unchanged (storeTasksUnchanged).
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

// tasksUnchecked: the stores whose task files are not as a start of this
// Zonewiki left them, so that this start reads them, to file tasks by
// month and list, write hand-edited files in Zonewiki's format and give a
// shared task its list. The mark says that a start did all of that, and
// names for each store the commit its task files were last Zonewiki's at
// (it follows Zonewiki's own commits of them: NoteTaskCommit); a store
// isn't among them where git says that nothing else wrote a task file
// since: none differs from what is committed (a file edited by hand, a
// write whose commit failed), and no commit after the mark's touches one
// (a commit by hand, one pulled from elsewhere). Every store where the
// mark can't be read, the wiki keeps no history, or a task folder's store
// can't be told. What a month's end leaves to file is seen without that
// (TaskFiles.Unfiled).
func (tk *Tasks) tasksUnchecked() map[storage.StoreKey]bool {
	all := map[storage.StoreKey]bool{}
	for _, key := range tk.HistoryKeys() {
		all[key] = true
	}
	mark, err := os.ReadFile(tk.TasksCheckedPath())
	if err != nil || !tk.Cfg.Caps.History {
		return all
	}
	heads := TasksMarkHeads(string(mark))
	dirs := map[storage.StoreKey][]string{}
	for _, dir := range tk.taskDirs() {
		key, _, err := tk.HistoryOfRel(dir)
		if err != nil {
			return all
		}
		dirs[key] = append(dirs[key], dir)
	}
	unchecked := map[storage.StoreKey]bool{}
	for key := range all {
		if !tk.hasHistory(key) || !tk.storeTasksUnchanged(key, heads[key], dirs[key]) {
			unchecked[key] = true
		}
	}
	return unchecked
}

// storeTasksUnchanged: the task files' folders dirs of the store key are
// as its commit head (its line of the mark; "" none: false) left them
// (tasksUnchangedSince); false where its history can't be opened.
func (tk *Tasks) storeTasksUnchanged(key storage.StoreKey, head storage.Version, dirs []string) bool {
	h, err := tk.HistoryIn(key)
	if err != nil || head == "" || !storage.VersionForm(h, string(head)) {
		return false
	}
	return len(dirs) == 0 || tasksUnchangedSince(context.Background(), h, head, storage.Under(dirs...))
}

// tasksUnchangedSince: nothing in the task files' folders (in) differs
// from what is committed, and no commit after head changed one of them;
// false where the history couldn't say either (a failed status or log is
// no "all committed" or "none since"), and where head is no longer there.
// The log is asked only where head isn't the newest commit any more. What
// differs is asked before which is the newest: a commit made in between is
// then seen as one after head.
func tasksUnchangedSince(ctx context.Context, h storage.History, head storage.Version, in storage.Scope) bool {
	if files, err := h.Unversioned(ctx, storage.UnversionedAsk{In: in}); err != nil || len(files) > 0 {
		return false
	}
	now, err := h.Head(ctx)
	if err != nil || now == "" {
		return false
	}
	if now == head {
		return true
	}
	committed := false
	err = h.Log(ctx, storage.LogAsk{In: in, Upto: now, After: head, Max: 1}, func(storage.Change) bool {
		committed = true
		return false
	})
	return err == nil && !committed
}

// TaskMarkDelay: how long after a commit of task files the mark follows it
// (once for the commits of a burst).
// Open to the tests of news and spaces, which shorten it.
//
//zone:door news_test spaces_test
var TaskMarkDelay = 3 * time.Second

// taskFilesTouched: a task file is among the changed paths:
// in the shared tasks' folder (main/_tasks) or in a _tasks
// folder in a user's folder or a made space's (dev/_tasks).
func taskFilesTouched(changed []string) bool {
	shared := path.Join(place.MainFolder(), taskfiles.DirName)
	for _, f := range changed {
		if f == shared || strings.HasPrefix(f, shared+"/") ||
			(place.InUserFolder(f) || place.InSpaceFolder(f)) && strings.Contains(f, "/"+taskfiles.DirName+"/") {
			return true
		}
	}
	return false
}

// NoteTaskCommit: Zonewiki made the commit v (of its store) of these files (as git names
// them). When a task file is among them, the mark moves to that commit
// soon, so that the next start still takes the task files for Zonewiki's own:
// to Zonewiki's commit, not to wherever the repository is by then, so a commit
// by someone else after it is still seen. A store whose line the start left
// empty (markTasksChecked: its tasks not filed) keeps it so: the next start
// reads them. A Zonewiki that stops before that
// reads them all once at its next start.
func (tk *Tasks) NoteTaskCommit(changed []string, v storage.VersionAt) {
	if !taskFilesTouched(changed) {
		return
	}
	tk.tasksSetUp.Lock()
	defer tk.tasksSetUp.Unlock()
	wiki := tk.Cfg.Data
	if tk.tasksSetUp.wiki != wiki {
		return
	}
	if head, there := tk.tasksSetUp.commits[v.Store]; there && head == "" {
		return
	}
	if tk.tasksSetUp.commits == nil {
		tk.tasksSetUp.commits = map[storage.StoreKey]storage.Version{}
	}
	tk.tasksSetUp.commits[v.Store] = v.ID
	if tk.tasksSetUp.timer == nil {
		// The mark is written under the lock: once whoever ends the wiki
		// (a test, when its folder goes) has taken the lock and said that
		// no task files are set up any more, nothing is written there.
		tk.tasksSetUp.timer = time.AfterFunc(TaskMarkDelay, func() {
			tk.tasksSetUp.Lock()
			defer tk.tasksSetUp.Unlock()
			tk.tasksSetUp.timer = nil
			if tk.tasksSetUp.wiki == wiki {
				tk.writeTasksMark(tk.tasksSetUp.commits)
			}
		})
	}
}

// EndTasksMark: no mark of the task files follows a commit from now on
// (NoteTaskCommit), and one waiting to be written is not (Settle's part).
func (tk *Tasks) EndTasksMark() {
	tk.tasksSetUp.Lock()
	tk.tasksSetUp.wiki = ""
	if tk.tasksSetUp.timer != nil {
		tk.tasksSetUp.timer.Stop()
	}
	tk.tasksSetUp.Unlock()
}

// markTasksChecked notes that this start left the task files as it leaves
// them (tasksUnchecked), at the commit the repository is at; not when it
// couldn't (ok false): the next start reads them again. So it does those
// of a store where none of owners, whose files this start filed, keeps
// them: a space's whose file couldn't be read, or an ended one's.
func (tk *Tasks) markTasksChecked(ok bool, owners []access.Owner) {
	if !ok {
		_ = os.Remove(tk.TasksCheckedPath())
		return
	}
	filed := map[storage.StoreKey]bool{}
	for _, o := range owners {
		if key, err := tk.TaskFiles.OwnerStore(o); err == nil {
			filed[key] = true
		}
	}
	heads := map[storage.StoreKey]storage.Version{}
	for _, key := range tk.HistoryKeys() {
		heads[key] = "" // not filed, none, or not known: a line no start takes
		if h, err := tk.HistoryIn(key); err == nil && filed[key] && tk.Cfg.Caps.History {
			heads[key], _ = h.Head(context.Background())
		}
	}
	tk.tasksSetUp.Lock()
	tk.tasksSetUp.wiki, tk.tasksSetUp.commits = tk.Cfg.Data, maps.Clone(heads)
	tk.tasksSetUp.Unlock()
	tk.writeTasksMark(heads)
}

// writeTasksMark: the mark written, naming heads (TasksCheckedMark), renamed
// into place: whoever reads it meanwhile sees no mix of two.
func (tk *Tasks) writeTasksMark(heads map[storage.StoreKey]storage.Version) {
	_ = os.MkdirAll(filepath.Dir(tk.TasksCheckedPath()), 0o777)
	_ = atomicfile.Write(tk.TasksCheckedPath(), TasksCheckedMark(heads))
}
