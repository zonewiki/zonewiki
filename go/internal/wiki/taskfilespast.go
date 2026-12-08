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
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// mixedPastFile: the file in .zone/ that keeps mixedPast.
const mixedPastFile = "task-files-mixed.json"

// mixedPastRetry: how long after git failed to answer mixedPast asks it
// again (a time limit reached, git not there, the commit it names gone):
// until it answers whole, the main space's folder's past stays closed to
// everyone.
const mixedPastRetry = time.Minute

// seesTaskFilesPast: user may read what the history holds of the task
// id's files at rel, in the folder of the place p (HistoryPlaceOf), as the
// commit at left it ("": any version of it): who is in that space,
// whether or not they see the task now (one that moved away, one deleted
// for good), and no one else, the task's readers elsewhere neither: only
// that space's tasks' files are ever committed there (a new task's
// dialog's wait in its uploader's own space, taskFilesOwner). Never a
// visitor, who sees no task. In the main space's folder no one reads what
// was committed there before the upgrade (closedTaskFilesPast).
func (wk *Wiki) seesTaskFilesPast(user Asker, rel, id string, p Place, at string) bool {
	if user.Name == store.Visitor || !place.TaskFolderRE.MatchString(id) || wk.closedTaskFilesPast(rel, at) {
		return false
	}
	return wk.Sees(p, user)
}

// closedTaskFilesPast: with users, rel is a task's file in the main
// space's folder (_tasks/files/<id>/ at the wiki's top) whose version at
// the commit at, a commit that changed it or any later one ("": every
// version), was committed there before the upgrade (mixedPast), when that
// folder kept every task's files whatever its space: closed to everyone,
// as every version of that folder is while mixedPast isn't known. What a
// commit deleted is the version it took away, committed when that was.
func (wk *Wiki) closedTaskFilesPast(rel, at string) bool {
	id, ok := taskFileAt(rel)
	if !ok || !mainTaskFile(rel) || wk.Settings().Users == nil {
		return false
	}
	past, known := wk.mixedPast()
	switch {
	case !known:
		return true
	case !past.ids[strings.ToLower(id)]:
		return false // nothing of it was there before the upgrade
	case at == "" || past.commits[at]:
		return true
	}
	m := &wk.mixedTaskPast
	key := at + "\x00" + rel
	m.Lock()
	closed, asked := m.versions[key]
	m.Unlock()
	if asked {
		return closed
	}
	closed, sure := wk.committedBefore(past, rel, at)
	if sure {
		m.Lock()
		if len(m.versions) >= 10000 {
			clear(m.versions)
		}
		m.versions[key] = closed
		m.Unlock()
	}
	return closed
}

// committedBefore: the version of rel at the commit at was committed by
// a commit that isn't one after the upgrade: the last commit up to at that
// changed rel, or where that one deleted it, the one before that wrote
// what it deleted. A commit after the upgrade is one made on past.upTo, a
// descendant of it; any other (one of its history, one of a branch that
// left the history before it and came back since, one a host rewrote
// under a new name) counts as before. sure false where git didn't answer,
// which counts as before.
func (wk *Wiki) committedBefore(past taskFilesPast, rel, at string) (before, sure bool) {
	last := func(from string) (string, bool) {
		r := wk.RunGit("rev-list", "-1", from, "--", rel)
		return strings.TrimSpace(r.Stdout), r.Code == 0
	}
	in := func(c string) (bool, bool) {
		if past.commits[c] || c == past.upTo {
			return true, true
		}
		switch wk.RunGit("merge-base", "--is-ancestor", past.upTo, c).Code {
		case 0:
			return false, true
		case 1:
			return true, true
		}
		return true, false
	}
	wrote, ok := last(at)
	if !ok || wrote == "" {
		return true, ok // no version there: nothing to read
	}
	if b, ok := in(wrote); b || !ok {
		return true, ok
	}
	if wk.RunGit("cat-file", "-e", wrote+":"+rel).Code == 0 {
		return false, true
	}
	if wrote, ok = last(wrote + "^"); !ok || wrote == "" {
		return true, ok
	}
	return in(wrote)
}

// taskFilesPast: what the history held in the main space's _tasks/files/
// when Zonewiki first asked (mixedPast): the commit HEAD named then (upTo,
// "" for a history without one), the ids (in lower case) of the tasks
// whose files its history holds there, and those of its commits that
// changed a file there.
type taskFilesPast struct {
	upTo    string
	ids     map[string]bool
	commits map[string]bool
}

// taskFilesPastKept: taskFilesPast as mixedPastFile keeps it.
type taskFilesPastKept struct {
	UpTo    *string  `json:"upto"`
	IDs     []string `json:"ids"`
	Commits []string `json:"commits"`
}

// mixedPast: what the history holds in the main space's _tasks/files/ as
// it was when this Zonewiki first asked, at its first start (after the
// upgrade's commit, before anything is committed there): before then a
// task's files lay there whatever its task's space (a private task's, a
// group's), so that past is no space's; after, only the main space's
// tasks' files are committed there. A wiki that needed no upgrade has
// nothing there then. Read from .zone/ (mixedPastFile), or made from the
// history (mixedPastOfGit) and kept there, once: what is made later, from
// a longer history, would close the main space's own past too. A file
// that can't be read, or one an earlier Zonewiki kept without the commit,
// is made again (it closes more, never less); one that can't be written is
// said, and what was made is kept for as long as Zonewiki runs. known
// false while git hasn't answered whole (it failed, ran out of time, isn't
// there, or the kept commit is no commit of the history any more): nothing
// is kept then, and git is asked again after mixedPastRetry.
func (wk *Wiki) mixedPast() (past taskFilesPast, known bool) {
	m := &wk.mixedTaskPast
	m.Lock()
	defer m.Unlock()
	path := wk.StatePath(mixedPastFile)
	if m.path != path {
		m.path, m.past, m.triedAt, m.versions = path, nil, time.Time{}, map[string]bool{}
	}
	if m.past != nil {
		return *m.past, true
	}
	if !m.triedAt.IsZero() && time.Since(m.triedAt) < mixedPastRetry {
		return past, false
	}
	var kept taskFilesPastKept
	raw, err := os.ReadFile(path)
	if err == nil && json.Unmarshal(raw, &kept) == nil && kept.UpTo != nil && kept.IDs != nil {
		past = taskFilesPast{upTo: *kept.UpTo, ids: setOf(kept.IDs), commits: setOf(kept.Commits)}
		if past.upTo != "" && wk.RunGit("cat-file", "-e", past.upTo+"^{commit}").Code != 0 {
			err = errors.New("its commit " + past.upTo + " isn't there")
		}
	} else if past, err = wk.mixedPastOfGit(); err == nil {
		kept = taskFilesPastKept{&past.upTo, tasksyntax.SortedKeys(past.ids), tasksyntax.SortedKeys(past.commits)}
		b, _ := json.Marshal(kept)
		if err := atomicfile.WriteDurable(path, string(b)+"\n", 0o600); err != nil {
			oplog.Logf("%s can't be written (%v): the past of %d tasks' files in %s/ stays closed while Zonewiki runs, and is read again next time",
				path, err, len(past.ids), place.TaskFilesDir)
		}
	}
	if err != nil {
		m.triedAt = time.Now()
		if !errors.Is(err, errNoGit) { // a wiki kept without git reads no past
			oplog.Logf("the history of %s/ can't be read (%v): its past stays closed to everyone, and is read again in a minute", place.TaskFilesDir, err)
		}
		return taskFilesPast{}, false
	}
	m.past = &past
	return past, true
}

// setOf: the strings as a set.
func setOf(list []string) map[string]bool {
	set := make(map[string]bool, len(list))
	for _, s := range list {
		set[s] = true
	}
	return set
}

// errNoGit: git isn't on the path (mixedPastOfGit), though the wiki may
// keep a history it reads once git is there.
var errNoGit = errors.New("git isn't there")

// mixedPastOfGit: mixedPast, from git's log of HEAD: every path that
// taskFileAt reads in the main space's folder, in any case, its commit and
// its task's id; nothing for a wiki without a history, or one whose
// history has no commit yet (no branch at all). An error where git didn't
// answer whole: it isn't there (errNoGit), it failed, ran out of time, or
// HEAD names no commit while branches are there.
func (wk *Wiki) mixedPastOfGit() (taskFilesPast, error) {
	past := taskFilesPast{ids: map[string]bool{}, commits: map[string]bool{}}
	if !wk.Cfg.GitEnabled {
		return past, errNoGit
	}
	if !pagefiles.Exists(filepath.Join(wk.Cfg.Data, ".git")) {
		return past, nil
	}
	head := wk.RunGit("rev-parse", "--verify", "-q", "HEAD^{commit}")
	if head.Code != 0 {
		if refs := wk.RunGit("for-each-ref", "--count=1"); refs.Code == 0 && strings.TrimSpace(refs.Stdout) == "" {
			return past, nil
		}
		return past, errors.New("HEAD names no commit")
	}
	past.upTo = strings.TrimSpace(head.Stdout)
	log := wk.RunGitFor(10*time.Minute, "log", "-z", "--format=\x1e%H", "--name-only", "--no-renames", past.upTo)
	if log.Code != 0 {
		return past, fmt.Errorf("git log: %s", strings.TrimSpace(log.Stderr))
	}
	for _, record := range history.LogRecords(log.Stdout) {
		for _, name := range record.Fields {
			name = strings.TrimSpace(name)
			if id, ok := taskFileAt(name); ok && mainTaskFile(name) {
				past.ids[strings.ToLower(id)] = true
				past.commits[record.Head] = true
			}
		}
	}
	return past, nil
}

// mayCarryTaskFiles: why the files of the task t can't go with it to the
// list name of owner to (carryTaskFiles), nil when they can or there are
// none to move: in the folder they go to, something that is no folder
// where a folder is needed, or no file where a file goes (a file system
// that is full can't be told beforehand: MendTaskFiles ends that move at
// the next start). Asked before a write moves the task, so that a refusal
// leaves it all as it was.
func (wk *Wiki) mayCarryTaskFiles(t *Task, to Owner, name string) error {
	from := place.TaskFilesFolder(t.Owner, t.ID)
	dest := place.TaskFilesFolder(to, t.ID)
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
		return refusal.RefuseAs(refusal.RefusedConflict, msgTaskFilesStay, name, in)
	}
	return nil
}

// MendTaskFiles: at start, with users, the files of each task that lie in
// another folder than its space's (a carry cut off by a kill or a full
// disk, a wiki moved into spaces/ before the files went with their tasks,
// where they lie in the main space's folder and answer no one) go to its
// space's, and the files a new task's dialog left in the main space's
// folder to its uploader's own; each said in the log, all in one commit by
// Zonewiki. Where the folder they go to has a file of the same name (an
// upload since, which may be newer), that one stays and the leftover goes
// beside it under a free name, unless it holds the same bytes (pagefiles.MendInto):
// no file leaves the disk without going into that commit where it then
// lies. Only toward the task's own space, or the uploader's: a folder of
// no task, and one that already is where it belongs, stays.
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
			if !e.IsDir() || !place.TaskFolderRE.MatchString(id) {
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
		if err := pagefiles.MendInto(src, dest); err != nil {
			oplog.Logf("the files of the task %s lie in %s/, not in its space's folder, and can't go to %s/: %v", m.id, m.here, m.to, err)
		} else {
			oplog.Logf("the files of the task %s lay in %s/, not in its space's folder: moved to %s/", m.id, m.here, m.to)
		}
		paths = append(paths, src, dest)
	}
	wk.TaskFiles.Release()
	if len(paths) > 0 {
		if err := wk.GitCommit("", commitwords.TaskFilesMended.Say(), paths...); err != nil {
			oplog.Logf("the tasks' files moved to their spaces can't be committed: %v", err)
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
		return place.TaskFilesFolder(t.Owner, id), true
	}
	if by := wk.unsavedBy(id); by != "" && here == place.TaskFilesFolder(taskmodel.SharedOwner, id) {
		return place.TaskFilesFolder(taskmodel.UserOwner(by), id), true
	}
	return "", false
}

// TaskFolderElsewhere: some space's folder other than owner's holds a
// folder of the task id's files: a deleted task's of another space, a
// dialog's not saved, which a task restored or imported under that id into
// owner's space must not take up (it is skipped, as a task whose id is
// there). So does owner's own folder where it is the main space's and
// holds files of an id whose files lay there before the upgrade (mixedPast:
// a task deleted for good then, a private or a group's task's, is no one's),
// unless the task comes back as Zonewiki had it (known: the undo of its
// delete).
func (wk *Wiki) TaskFolderElsewhere(id string, owner Owner, known bool) bool {
	mine := place.TaskFilesFolder(owner, id)
	for _, folder := range wk.taskFilesFolders() {
		here := folder + "/" + id
		if here == mine {
			if !known && wk.closedTaskFilesPast(here+"/", "") && pagefiles.Exists(filepath.Join(wk.Cfg.Data, filepath.FromSlash(here))) {
				return true
			}
			continue
		}
		if _, err := os.Lstat(filepath.Join(wk.Cfg.Data, filepath.FromSlash(here))); !errors.Is(err, fs.ErrNotExist) {
			return true
		}
	}
	return false
}
