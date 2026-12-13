// What a start does over every task file (filed by month and list, in
// Zonewiki's format, a shared task in no list put into #general), and the
// mark that lets later starts leave it out (Storage in docs/spec/tasks.md).

package content

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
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
// every start: when the task files are as a start left them (TasksChecked)
// only what a month's end leaves to file is done (TaskFiles.Unfiled).
func (cn *Content) SetUpTasks() {
	checked := cn.TasksChecked()
	ok := true
	if owners := cn.filedOwners(); !checked || cn.TaskFiles.Unfiled(owners) {
		if err := cn.TaskFiles.ArchiveOldClosed(owners, commitwords.TaskFilesRewritten.Say(), commitwords.TasksArchived.Say()); err != nil {
			ok = false
			oplog.Logf("Some task files couldn't be read to file them (the next start tries again): %v", err)
		}
	}
	if !checked {
		if err := cn.FileInGeneral(); err != nil {
			ok = false
			oplog.Logf("The shared tasks without a list couldn't be given the list #%s (the next start tries again): %v", tasksyntax.GeneralListName, err)
		}
	}
	cn.markTasksChecked(ok)
}

// filedOwners: the owners whose task files a start files (EveryOwner):
// not an ended space's, whose lists are closed until it is restored, nor
// one whose space's file can't be read (TasksClosed).
func (cn *Content) filedOwners() []access.Owner {
	s := cn.Settings()
	return slices.DeleteFunc(cn.TaskFiles.EveryOwner(), func(o access.Owner) bool { return s.TasksClosed(cn.OwnerPlace(o)) })
}

// signedIn: the settings s as they would be once the user of that name
// can sign in again: s itself for an account that can, else a copy in
// which theirs is disabled or waits for approval no more, their other
// facts (their groups, their role) as they are; nil for a name that is no
// account. Who a member list takes in under them (UserIn, as a place's
// people are: PlaceSeers) is whom a watch follows to the place
// (WatchesMoved): so no more than they see once back, and nothing to who
// isn't on a space's list (an admin too), and a watch doesn't stay on a
// page that is gone, which a page made under that name later would take
// up.
func (cn *Content) SignedIn(s *people.Settings, name string) *people.Settings {
	u := s.Users[name]
	switch {
	case u == nil:
		return nil
	case !u.Disabled && !u.Pending: // as the settings file has it, pending is disabled too
		return s
	}
	cn.SignedInCopies.Add(1)
	them := *u
	them.Disabled, them.Pending = false, false
	back := s.WithUsers(maps.Clone(s.Users))
	back.Users[name] = &them
	return back
}

// FileInGeneral: a shared task is always in a list. One in none (a wiki
// from before its first user, a file edited by hand) goes to the shared
// list "general" (or the one whose name looks the same,
// tasksyntax.GeneralIn), made for it, and is filed in its folder, in one
// commit by Zonewiki. A task file that can't be read stops it before
// anything is written. Asked at a start whose mark doesn't match
// (SetUpTasks), and by the naming, before the first users are in effect.
func (cn *Content) FileInGeneral() error {
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	type taskFile struct {
		path    string
		tasks   []*access.Task
		changed bool
	}
	var files []*taskFile
	var strays []*access.Task
	all, err := cn.TaskFiles.Files([]access.Owner{taskmodel.SharedOwner})
	if err != nil {
		return unlistedTaskFiles(err)
	}
	for _, f := range all {
		tasks, err := cn.TaskFiles.ReadStrict(f.Path)
		if err != nil {
			return errors.New(f.Path + ": " + err.Error())
		}
		tf := &taskFile{path: f.Path, tasks: tasks}
		for _, t := range tasks {
			if t.List == "" {
				tf.changed, strays = true, append(strays, t)
			}
		}
		files = append(files, tf)
	}
	if len(strays) == 0 {
		return nil
	}
	shared, err := cn.TaskFiles.ReadListsStrict(taskmodel.SharedOwner)
	if err != nil {
		return err
	}
	general, made := tasksyntax.GeneralIn(shared)
	for _, t := range strays {
		t.List = general
	}
	cn.TaskFiles.Hold()
	var written []string
	for _, f := range files {
		if f.changed {
			if err := taskfiles.Write(f.path, f.tasks, cn.Cfg.Sync); err != nil {
				return err
			}
			written = append(written, f.path)
		}
	}
	if made {
		path, err := cn.TaskFiles.WriteListsOf(taskmodel.SharedOwner, shared)
		if err != nil {
			return err
		}
		written = append(written, path...)
	}
	oplog.Logf("lists: %s in #%s", history.Counted(len(strays), "shared task without a list is",
		"shared tasks without a list are"), general)
	err = cn.TaskFiles.FileByListLocked(access.Asker{}, commitwords.GeneralFilled.Say(general),
		[]access.Owner{taskmodel.SharedOwner}, tasksyntax.NonEmpty(written)...)
	if errors.Is(err, storage.ErrNotCommitted) {
		return pagefiles.NotCommitted(err)
	}
	return err
}

// TasksCheckedPath: the mark that the task files are as a start of this
// Zonewiki leaves them, in Zonewiki's folder of the wiki (out of git).
func (cn *Content) TasksCheckedPath() string { return cn.StatePath("tasks-checked") }

// tasksCheckedMark: what the mark says: the layout a start leaves (2: each
// list's tasks in its folder), that a shared task is always in a list,
// which a start sees to ("users=true": what it said when that was so only
// in a wiki with users, so a mark left before the wiki had them doesn't
// match), and the commit the repository was at.
func (cn *Content) tasksCheckedMark(head string) string {
	return "2 users=true head=" + head + "\n"
}

// taskDirs: the folders of the task files, as git names them: the wiki's
// and each user's that is there.
func (cn *Content) taskDirs() []string {
	var dirs []string
	for _, o := range cn.TaskFiles.EveryOwner() {
		if dir := cn.TaskFiles.Dir(o); pagefiles.IsDir(dir) {
			if rel, ok := cn.WikiRel(dir); ok {
				dirs = append(dirs, rel)
			}
		}
	}
	return dirs
}

// TasksChecked: the task files are as a start of this Zonewiki left them, so
// this start needn't read them all to file tasks by month and list, write
// hand-edited files in Zonewiki's format and give a shared task its list. The
// mark says that a start did all of that, and names the commit the task files were last Zonewiki's at
// (it follows Zonewiki's own commits of them: NoteTaskCommit); and git says
// that nothing else wrote a task file since: none differs from what is
// committed (a file edited by hand, a write whose commit failed), and no
// commit after the mark's touches one (a commit by hand, one pulled from
// elsewhere). Without git, or without the mark, they are read. What a
// month's end leaves to file is seen without that (TaskFiles.Unfiled).
func (cn *Content) TasksChecked() bool {
	mark, err := os.ReadFile(cn.TasksCheckedPath())
	if err != nil || !cn.Cfg.GitEnabled || !pagefiles.IsDir(filepath.Join(cn.Cfg.Data, ".git")) {
		return false
	}
	head, found := strings.CutPrefix(strings.TrimSpace(string(mark)), strings.TrimSpace(cn.tasksCheckedMark("")))
	if !found || !history.ShaRE.MatchString(head) {
		return false
	}
	dirs := cn.taskDirs()
	if len(dirs) == 0 {
		return true
	}
	h, ok := storage.HistoryOf(cn.PageStore())
	if !ok {
		return false
	}
	return tasksUnchangedSince(context.Background(), h, storage.Version(head), storage.Under(dirs...))
}

// tasksUnchangedSince: nothing in the task files' folders (in) differs
// from what is committed, and no commit after head changed one of them;
// false where the history couldn't say either (a failed status or log is
// no "all committed" or "none since"), and where head is no longer there.
func tasksUnchangedSince(ctx context.Context, h storage.History, head storage.Version, in storage.Scope) bool {
	if files, err := h.Unversioned(ctx, storage.UnversionedAsk{In: in}); err != nil || len(files) > 0 {
		return false
	}
	committed := false
	err := h.Log(ctx, storage.LogAsk{In: in, After: head, Max: 1}, func(storage.Change) bool {
		committed = true
		return false
	})
	return err == nil && !committed
}

// TaskMarkDelay: how long after a commit of task files the mark follows it
// (once for the commits of a burst).
var TaskMarkDelay = 3 * time.Second

// NoteTaskCommit: Zonewiki made the commit sha of these files (as git names
// them). When a task file is among them, the mark moves to that commit
// soon, so that the next start still takes the task files for Zonewiki's own:
// to Zonewiki's commit, not to wherever the repository is by then, so a commit
// by someone else after it is still seen. A Zonewiki that stops before that
// reads them all once at its next start.
func (cn *Content) NoteTaskCommit(changed []string, sha string) {
	touches := false
	for _, f := range changed {
		touches = touches || f == taskfiles.DirName || strings.HasPrefix(f, taskfiles.DirName+"/") ||
			place.InUserFolder(f) && strings.Contains(f, "/"+taskfiles.DirName+"/")
	}
	if !touches {
		return
	}
	cn.tasksSetUp.Lock()
	defer cn.tasksSetUp.Unlock()
	wiki := cn.Cfg.Data
	if cn.tasksSetUp.wiki != wiki {
		return
	}
	cn.tasksSetUp.commit = sha
	if cn.tasksSetUp.timer == nil {
		// The mark is written under the lock: once whoever ends the wiki
		// (a test, when its folder goes) has taken the lock and said that
		// no task files are set up any more, nothing is written there.
		cn.tasksSetUp.timer = time.AfterFunc(TaskMarkDelay, func() {
			cn.tasksSetUp.Lock()
			defer cn.tasksSetUp.Unlock()
			cn.tasksSetUp.timer = nil
			if cn.tasksSetUp.wiki == wiki {
				cn.writeTasksMark(cn.tasksSetUp.commit)
			}
		})
	}
}

// EndTasksMark: no mark of the task files follows a commit from now on
// (NoteTaskCommit), and one waiting to be written is not (Settle's part).
func (cn *Content) EndTasksMark() {
	cn.tasksSetUp.Lock()
	cn.tasksSetUp.wiki = ""
	if cn.tasksSetUp.timer != nil {
		cn.tasksSetUp.timer.Stop()
	}
	cn.tasksSetUp.Unlock()
}

// markTasksChecked notes that this start left the task files as it leaves
// them (TasksChecked), at the commit the repository is at; not when it
// couldn't (ok false): the next start reads them again.
func (cn *Content) markTasksChecked(ok bool) {
	if !ok {
		_ = os.Remove(cn.TasksCheckedPath())
		return
	}
	cn.tasksSetUp.Lock()
	cn.tasksSetUp.wiki = cn.Cfg.Data
	cn.tasksSetUp.Unlock()
	var head storage.Version
	if h, ok := storage.HistoryOf(cn.PageStore()); ok && cn.Cfg.GitEnabled {
		head, _ = h.Head(context.Background()) // none, or not known: a mark no start takes
	}
	cn.writeTasksMark(string(head))
}

func (cn *Content) writeTasksMark(commit string) {
	_ = os.MkdirAll(filepath.Dir(cn.TasksCheckedPath()), 0o777)
	_ = os.WriteFile(cn.TasksCheckedPath(), []byte(cn.tasksCheckedMark(commit)), 0o666)
}
