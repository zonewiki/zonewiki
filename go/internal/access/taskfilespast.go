// A task's files in the history: what the history holds under a space's
// _tasks/files/<id>/ is that space's past (seesTaskFilesPast), but for what
// the main space's folder holds from when every task's files were kept
// there (MixedPast), closed to everyone. Moving and mending the files on
// disk is taskfilesmend.go's.

package access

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
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"
)

// MixedPastFile: the file in .zone/ that keeps MixedPast.
const MixedPastFile = "task-files-mixed.json"

// MixedPastRetry: how long after git failed to answer MixedPast asks it
// again (a time limit reached, git not there, the commit it names gone):
// until it answers whole, the main space's folder's past stays closed to
// everyone.
const MixedPastRetry = time.Minute

// seesTaskFilesPast: user may read what the history holds of the task
// id's files at rel, in the folder of the place p (HistoryPlaceOf), as the
// commit at left it ("": any version of it): who is in that space,
// whether or not they see the task now (one that moved away, one deleted
// for good), and no one else, the task's readers elsewhere neither: only
// that space's tasks' files are ever committed there (a new task's
// dialog's wait in its uploader's own space, taskFilesOwner). Never a
// visitor, who sees no task. In the main space's folder no one reads what
// was committed there before the upgrade (ClosedTaskFilesPast).
func (ac *Access) seesTaskFilesPast(user Asker, rel, id string, p place.Place, at string) bool {
	if user.Name == store.Visitor || !place.TaskFolderRE.MatchString(id) || ac.ClosedTaskFilesPast(rel, at) {
		return false
	}
	return ac.Sees(p, user)
}

// ClosedTaskFilesPast: with users, rel is a task's file in the main
// space's folder (_tasks/files/<id>/ at the wiki's top) whose version at
// the commit at, a commit that changed it or any later one ("": every
// version), was committed there before the upgrade (MixedPast), when that
// folder kept every task's files whatever its space: closed to everyone,
// as every version of that folder is while MixedPast isn't known. What a
// commit deleted is the version it took away, committed when that was.
func (ac *Access) ClosedTaskFilesPast(rel, at string) bool {
	id, ok := taskFileAt(rel)
	if !ok || !mainTaskFile(rel) || ac.Settings().Users == nil {
		return false
	}
	past, known := ac.MixedPast()
	switch {
	case !known:
		return true
	case !past.ids[strings.ToLower(id)]:
		return false // nothing of it was there before the upgrade
	case at == "" || past.commits[at]:
		return true
	}
	m := &ac.MixedTaskPast
	key := at + "\x00" + rel
	m.Lock()
	closed, asked := m.Versions[key]
	m.Unlock()
	if asked {
		return closed
	}
	closed, sure := ac.committedBefore(past, rel, at)
	if sure {
		m.Lock()
		if len(m.Versions) >= 10000 {
			clear(m.Versions)
		}
		m.Versions[key] = closed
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
// under a new name) counts as before. sure false where git didn't answer
// (whether wrote still has rel too), which counts as before.
func (ac *Access) committedBefore(past TaskFilesPast, rel, at string) (before, sure bool) {
	last := func(from string) (string, bool) {
		r := ac.RunGit("rev-list", "-1", from, "--", rel)
		return strings.TrimSpace(r.Stdout), r.Code == 0
	}
	in := func(c string) (bool, bool) {
		if past.commits[c] || c == past.upTo {
			return true, true
		}
		switch ac.RunGit("merge-base", "--is-ancestor", past.upTo, c).Code {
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
	switch has := ac.RunGit("ls-tree", "-z", wrote, "--", rel); {
	case has.Code != 0:
		return true, false // git couldn't say whether wrote deleted rel
	case has.Stdout != "":
		return false, true
	}
	if wrote, ok = last(wrote + "^"); !ok || wrote == "" {
		return true, ok
	}
	return in(wrote)
}

// TaskFilesPast: what the history held in the main space's _tasks/files/
// when Zonewiki first asked (MixedPast): the commit HEAD named then (upTo,
// "" for a history without one), the ids (in lower case) of the tasks
// whose files its history holds there, and those of its commits that
// changed a file there.
type TaskFilesPast struct {
	upTo    string
	ids     map[string]bool
	commits map[string]bool
}

// taskFilesPastKept: TaskFilesPast as MixedPastFile keeps it.
type taskFilesPastKept struct {
	UpTo    *string  `json:"upto"`
	IDs     []string `json:"ids"`
	Commits []string `json:"commits"`
}

// MixedPast: what the history holds in the main space's _tasks/files/ as
// it was when this Zonewiki first asked, at its first start (after the
// upgrade's commit, before anything is committed there): before then a
// task's files lay there whatever its task's space (a private task's, a
// group's), so that past is no space's; after, only the main space's
// tasks' files are committed there. A wiki that needed no upgrade has
// nothing there then. Read from .zone/ (MixedPastFile), or made from the
// history (mixedPastOfGit) and kept there, once: what is made later, from
// a longer history, would close the main space's own past too. A file
// that can't be read, or one an earlier Zonewiki kept without the commit,
// is made again (it closes more, never less); one that can't be written is
// said, and what was made is kept for as long as Zonewiki runs. known
// false while git hasn't answered whole (it failed, ran out of time, isn't
// there, or the kept commit is no commit of the history any more): nothing
// is kept then, and git is asked again after MixedPastRetry.
func (ac *Access) MixedPast() (past TaskFilesPast, known bool) {
	m := &ac.MixedTaskPast
	m.Lock()
	defer m.Unlock()
	path := ac.StatePath(MixedPastFile)
	if m.path != path {
		m.path, m.Past, m.TriedAt, m.Versions = path, nil, time.Time{}, map[string]bool{}
	}
	if m.Past != nil {
		return *m.Past, true
	}
	if !m.TriedAt.IsZero() && time.Since(m.TriedAt) < MixedPastRetry {
		return past, false
	}
	var kept taskFilesPastKept
	raw, err := os.ReadFile(path)
	if err == nil && json.Unmarshal(raw, &kept) == nil && kept.UpTo != nil && kept.IDs != nil {
		past = TaskFilesPast{upTo: *kept.UpTo, ids: setOf(kept.IDs), commits: setOf(kept.Commits)}
		if past.upTo != "" && ac.RunGit("cat-file", "-e", past.upTo+"^{commit}").Code != 0 {
			err = errors.New("its commit " + past.upTo + " isn't there")
		}
	} else if past, err = ac.mixedPastOfGit(); err == nil {
		kept = taskFilesPastKept{&past.upTo, tasksyntax.SortedKeys(past.ids), tasksyntax.SortedKeys(past.commits)}
		b, _ := json.Marshal(kept)
		if err := atomicfile.WriteDurable(path, string(b)+"\n", 0o600); err != nil {
			oplog.Logf("%s can't be written (%v): the past of %d tasks' files in %s/ stays closed while Zonewiki runs, and is read again next time",
				path, err, len(past.ids), place.TaskFilesDir)
		}
	}
	if err != nil {
		m.TriedAt = time.Now()
		if !errors.Is(err, errNoGit) { // a wiki kept without git reads no past
			oplog.Logf("the history of %s/ can't be read (%v): its past stays closed to everyone, and is read again in a minute", place.TaskFilesDir, err)
		}
		return TaskFilesPast{}, false
	}
	m.Past = &past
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

// mixedPastOfGit: MixedPast, from git's log of HEAD: every path that
// taskFileAt reads in the main space's folder, in any case, its commit and
// its task's id; nothing for a wiki without a history, or one whose
// history has no commit yet (no branch at all). An error where .git can't
// be looked at, and where git didn't answer whole: it isn't there
// (errNoGit), it failed, ran out of time, or HEAD names no commit while
// branches are there, or is detached at none.
func (ac *Access) mixedPastOfGit() (TaskFilesPast, error) {
	past := TaskFilesPast{ids: map[string]bool{}, commits: map[string]bool{}}
	if !ac.Cfg.GitEnabled {
		return past, errNoGit
	}
	if _, err := os.Stat(filepath.Join(ac.Cfg.Data, ".git")); errors.Is(err, fs.ErrNotExist) {
		return past, nil
	} else if err != nil {
		return past, err // a .git that can't be looked at is no proof of none
	}
	head := ac.RunGit("rev-parse", "--verify", "-q", "HEAD^{commit}")
	if head.Code != 0 {
		// rev-parse exits 1 for any failure: only an unborn branch (HEAD
		// names one) with no ref anywhere is no commit yet.
		if head.Code == 1 && ac.RunGit("symbolic-ref", "-q", "HEAD").Code == 0 {
			if refs := ac.RunGit("for-each-ref", "--count=1"); refs.Code == 0 && strings.TrimSpace(refs.Stdout) == "" {
				return past, nil
			}
		}
		return past, errors.New("HEAD names no commit")
	}
	past.upTo = strings.TrimSpace(head.Stdout)
	log := ac.RunGitFor(10*time.Minute, "log", "-z", "--format=\x1e%H", "--name-only", "--no-renames", past.upTo)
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
