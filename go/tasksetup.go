// What a start does over every task file, and when it can be left out
// (Storage in docs/spec/tasks.md).
package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// setUpTasks: what a start does over the task files: closed tasks filed by
// month, tasks filed by list and files written in Zonewiki's format
// (ArchiveOldClosed), and with users a shared task in no list given the
// list "general" (fileInGeneral). All of that reads and encodes every task
// of the wiki's years, so it is done when something may need it, not at
// every start: when the task files are as a start left them (tasksChecked)
// only what a month's end leaves to file is done (taskFiles.Unfiled).
func (wk *Wiki) setUpTasks() {
	checked := wk.tasksChecked()
	if !checked || wk.taskFiles.Unfiled() {
		wk.taskFiles.ArchiveOldClosed()
	}
	ok := true
	if !checked {
		if err := wk.fileInGeneral(); err != nil {
			ok = false
			logf("The shared tasks without a list couldn't be given the list #%s (the next start tries again): %v", generalListName, err)
		}
	}
	wk.markTasksChecked(ok)
}

// fileInGeneral: with users a shared task is always in a list. One in none
// (a wiki whose users were turned on later, a file edited by hand) goes to
// the shared list "general", made for it and pinned for the wiki, and is
// filed in its folder, in one commit by Zonewiki. A task file that can't be
// read stops it before anything is written.
func (wk *Wiki) fileInGeneral() error {
	if wk.settings().Users == nil {
		return nil
	}
	wk.taskFiles.Lock()
	defer wk.taskFiles.Unlock()
	type taskFile struct {
		path    string
		tasks   []*Task
		changed bool
	}
	var files []*taskFile
	moved := 0
	for _, f := range wk.taskFiles.Files([]Owner{taskmodel.SharedOwner}) {
		tasks, err := taskfiles.ReadStrict(f.Path)
		if err != nil {
			return errors.New(f.Path + ": " + err.Error())
		}
		tf := &taskFile{path: f.Path, tasks: tasks}
		for _, t := range tasks {
			if t.List == "" {
				t.List, tf.changed, moved = generalListName, true, moved+1
			}
		}
		files = append(files, tf)
	}
	if moved == 0 {
		return nil
	}
	shared, err := wk.taskFiles.ReadListsStrict(taskmodel.SharedOwner)
	if err != nil {
		return err
	}
	wk.taskFiles.Hold()
	var written []string
	for _, f := range files {
		if f.changed {
			if err := taskfiles.Write(f.path, f.tasks); err != nil {
				return err
			}
			written = append(written, f.path)
		}
	}
	if shared.Find(generalListName) == nil {
		shared.Lists = append(shared.Lists, &taskfiles.List{Name: generalListName, Settings: map[string]string{}})
		if !slices.Contains(shared.Pinned, generalListName) {
			shared.Pinned, shared.PinsSet = append(shared.Pinned, generalListName), true
		}
		path, err := wk.taskFiles.WriteListsOf(taskmodel.SharedOwner, shared)
		if err != nil {
			return err
		}
		written = append(written, path...)
	}
	written = append(written, wk.taskFiles.FileByListLocked([]Owner{taskmodel.SharedOwner})...)
	logf("lists: %d shared tasks without a list are in #%s", moved, generalListName)
	return wk.commitLists(asker{}, "Put the shared tasks without a list in #"+generalListName, written)
}

// tasksCheckedPath: the mark that the task files are as a start of this
// Zonewiki leaves them, in Zonewiki's folder of the wiki (out of git).
func (wk *Wiki) tasksCheckedPath() string { return wk.statePath("tasks-checked") }

// tasksCheckedMark: what the mark says: the layout a start leaves (2: each
// list's tasks in its folder), whether the wiki has users (with users a
// shared task is always in a list, which a start sees to), and the commit
// the repository was at.
func (wk *Wiki) tasksCheckedMark(head string) string {
	return "2 users=" + strconv.FormatBool(wk.settings().Users != nil) + " head=" + head + "\n"
}

// taskDirs: the folders of the task files, as git names them: the wiki's
// and each user's that is there.
func (wk *Wiki) taskDirs() []string {
	var dirs []string
	for _, o := range wk.taskFiles.EveryOwner() {
		if dir := wk.taskFiles.Dir(o); isDir(dir) {
			if rel, ok := wk.wikiRel(dir); ok {
				dirs = append(dirs, rel)
			}
		}
	}
	return dirs
}

// tasksChecked: the task files are as a start of this Zonewiki left them, so
// this start needn't read them all to file tasks by month and list, write
// hand-edited files in Zonewiki's format and give a shared task its list. The
// mark says that a start did all of that, for a wiki with users or without
// as it is now, and names the commit the task files were last Zonewiki's at
// (it follows Zonewiki's own commits of them: noteTaskCommit); and git says
// that nothing else wrote a task file since: none differs from what is
// committed (a file edited by hand, a write whose commit failed), and no
// commit after the mark's touches one (a commit by hand, one pulled from
// elsewhere). Without git, or without the mark, they are read. What a
// month's end leaves to file is seen without that (taskFiles.Unfiled).
func (wk *Wiki) tasksChecked() bool {
	mark, err := os.ReadFile(wk.tasksCheckedPath())
	if err != nil || !wk.cfg.GitEnabled || !isDir(filepath.Join(wk.cfg.Data, ".git")) {
		return false
	}
	head, found := strings.CutPrefix(strings.TrimSpace(string(mark)), strings.TrimSpace(wk.tasksCheckedMark("")))
	if !found || !shaRE.MatchString(head) {
		return false
	}
	dirs := wk.taskDirs()
	if len(dirs) == 0 {
		return true
	}
	r := wk.runGit(append([]string{"status", "--porcelain", "--untracked-files=all", "--"}, dirs...)...)
	if r.Code != 0 || strings.TrimSpace(r.Stdout) != "" {
		return false
	}
	// (An error: the mark's commit is no longer there.)
	r = wk.runGit(append([]string{"log", "--format=%H", head + "..HEAD", "--"}, dirs...)...)
	return r.Code == 0 && strings.TrimSpace(r.Stdout) == ""
}

// taskMarkDelay: how long after a commit of task files the mark follows it
// (once for the commits of a burst).
var taskMarkDelay = 3 * time.Second

// noteTaskCommit: Zonewiki made the commit sha of these files (as git names
// them). When a task file is among them, the mark moves to that commit
// soon, so that the next start still takes the task files for Zonewiki's own:
// to Zonewiki's commit, not to wherever the repository is by then, so a commit
// by someone else after it is still seen. A Zonewiki that stops before that
// reads them all once at its next start.
func (wk *Wiki) noteTaskCommit(changed []string, sha string) {
	touches := false
	for _, f := range changed {
		touches = touches || f == taskfiles.DirName || strings.HasPrefix(f, taskfiles.DirName+"/") ||
			inUsersFolder(f) && strings.Contains(f, "/"+taskfiles.DirName+"/")
	}
	if !touches {
		return
	}
	wk.tasksSetUp.Lock()
	defer wk.tasksSetUp.Unlock()
	wiki := wk.cfg.Data
	if wk.tasksSetUp.wiki != wiki {
		return
	}
	wk.tasksSetUp.commit = sha
	if wk.tasksSetUp.timer == nil {
		// The mark is written under the lock: once whoever ends the wiki
		// (a test, when its folder goes) has taken the lock and said that
		// no task files are set up any more, nothing is written there.
		wk.tasksSetUp.timer = time.AfterFunc(taskMarkDelay, func() {
			wk.tasksSetUp.Lock()
			defer wk.tasksSetUp.Unlock()
			wk.tasksSetUp.timer = nil
			if wk.tasksSetUp.wiki == wiki {
				wk.writeTasksMark(wk.tasksSetUp.commit)
			}
		})
	}
}

// markTasksChecked notes that this start left the task files as it leaves
// them (tasksChecked), at the commit the repository is at; not when it
// couldn't (ok false): the next start reads them again.
func (wk *Wiki) markTasksChecked(ok bool) {
	if !ok {
		_ = os.Remove(wk.tasksCheckedPath())
		return
	}
	wk.tasksSetUp.Lock()
	wk.tasksSetUp.wiki = wk.cfg.Data
	wk.tasksSetUp.Unlock()
	head := ""
	if wk.cfg.GitEnabled {
		head = strings.TrimSpace(wk.runGit("rev-parse", "HEAD").Stdout)
	}
	wk.writeTasksMark(head)
}

func (wk *Wiki) writeTasksMark(commit string) {
	_ = os.MkdirAll(filepath.Dir(wk.tasksCheckedPath()), 0o777)
	_ = os.WriteFile(wk.tasksCheckedPath(), []byte(wk.tasksCheckedMark(commit)), 0o666)
}
