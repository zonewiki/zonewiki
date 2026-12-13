// Writing tasks: the plan of which files a write touches, who may write
// them, the writes and the commit.

package taskfiles

import (
	"cmp"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/asker"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/oplog"
	"zonewiki/internal/taskmodel"
)

// ---- writing ----

// byOwner: tasks split by their owner, each of user's owners present (one
// whose last task left still gets its file written); a task of someone
// else's is refused: it can't have been read for user.
func (s *Store) byOwner(user asker.Asker, tasks []*Task) (map[Owner][]*Task, error) {
	out := map[Owner][]*Task{}
	for _, o := range s.Owners(user) {
		out[o] = []*Task{}
	}
	for _, t := range tasks {
		if _, ok := out[t.Owner]; !ok {
			return nil, errors.New("tasks: a task of " + t.Owner.String() + "'s in a write by " + user.Name)
		}
		out[t.Owner] = append(out[t.Owner], t)
	}
	return out, nil
}

// planned: a file a write writes, of owner's, and the tasks it is to
// hold. stays: it
// is kept when it holds none (an owner's own tasks.json and closed.json),
// where another file is removed, its folder too when nothing else is in
// it; create: it is written so even where it isn't there (the shared
// tasks.json of no list, when the shared tasks are some: a write of
// another place's tasks alone holds no file of the shared ones, which
// their readers would be told of); closed: one in another format that
// holds the same tasks is left as it is, unless the write reformats.
type planned struct {
	path                  string
	owner                 Owner
	tasks                 []*Task
	stays, create, closed bool
}

// plan: the files of user's owners and what each is to hold of active
// and, withClosed, of closed (planOpen, planClosed).
func (s *Store) plan(user asker.Asker, active, closed []*Task, withClosed bool) ([]planned, error) {
	open, err := s.byOwner(user, active)
	if err != nil {
		return nil, err
	}
	var shut map[Owner][]*Task
	if withClosed {
		if shut, err = s.byOwner(user, closed); err != nil {
			return nil, err
		}
	}
	var files []planned
	for _, o := range s.Owners(user) {
		mine := s.planOpen(user, o, open[o], len(open[o]) > 0)
		if withClosed {
			more, err := s.planClosed(user, o, shut[o])
			if err != nil {
				return nil, err
			}
			mine = append(mine, more...)
		}
		if err := s.unlisted(o, mine); err != nil {
			return nil, err
		}
		files = append(files, mine...)
	}
	return files, nil
}

// unlisted: ErrCorrupt (the folder logged) where owner's lists folder
// can't be listed and files, owner's, change one in it: a list's file
// that wasn't read is never written with only the tasks put into it.
func (s *Store) unlisted(owner Owner, files []planned) error {
	_, err := s.listedDirs(owner)
	if err == nil {
		return nil
	}
	in := filepath.Join(s.Dir(owner), ListsDirName) + string(filepath.Separator)
	for _, f := range files {
		if strings.HasPrefix(f.path, in) && !s.holds(f.path, f.tasks) {
			oplog.Logf("task files: %v", err)
			return ErrCorrupt
		}
	}
	return nil
}

// planOpen: the files of owner's open tasks, one in each folder a task
// goes to (dirOf), the new ones first, and in each of theirs that is
// there, those left without a task last (emptiesLast); create: planned's.
func (s *Store) planOpen(who asker.Asker, owner Owner, tasks []*Task, create bool) []planned {
	var order []string
	have := s.dirs(who, owner)
	in := map[string][]*Task{}
	for _, d := range have {
		in[d] = []*Task{}
	}
	for _, t := range tasks {
		d := s.dirOf(owner, t.List)
		if _, ok := in[d]; !ok {
			order = append(order, d)
		}
		in[d] = append(in[d], t)
	}
	order = append(order, have...)
	out := make([]planned, len(order))
	for i, d := range order {
		own := d == s.Dir(owner)
		out[i] = planned{path: openIn(d), owner: owner, tasks: in[d], stays: own, create: own && create && owner.Shared()}
	}
	return emptiesLast(out)
}

// planClosed: the files of owner's closed tasks, each list's in its
// folder, by month (this month's, and those without a usable date, in
// closed.json, an earlier one's in closed-YYYY-MM.json): a new one first,
// then every one there, or for a write that read some of them
// (ReadTasksForWriteLocked) those alone, whole, and one it didn't read
// that takes a task (one just closed, one filed under its month) with
// what it holds, read now, so it is never written without it; those left
// without a task last (emptiesLast).
func (s *Store) planClosed(who asker.Asker, owner Owner, closed []*Task) ([]planned, error) {
	var order []string
	if s.scope == nil {
		for _, d := range s.dirs(who, owner) {
			order = append(append(order, closedIn(d)), s.archivesIn(d)...)
		}
	} else {
		for p := range s.scope {
			if strings.HasPrefix(p, s.Dir(owner)+string(filepath.Separator)) {
				order = append(order, p)
			}
		}
		slices.Sort(order)
	}
	in := map[string][]*Task{}
	for _, p := range order {
		in[p] = []*Task{}
	}
	var fresh []string
	current := s.currentMonth()
	for _, t := range closed {
		p := closedIn(s.dirOf(owner, t.List))
		if m := pastMonthOf(t, current); m != "" {
			p = archiveIn(s.dirOf(owner, t.List), m)
		}
		if _, ok := in[p]; !ok {
			in[p] = []*Task{}
			there := false
			if s.scope != nil {
				var err error
				if there, err = s.exists(p); err != nil {
					oplog.Logf("task files: %v", err)
					return nil, ErrCorrupt
				}
			}
			if !there {
				fresh = append(fresh, p)
			} else {
				there, err := s.ReadStrict(p)
				if err != nil {
					return nil, err
				}
				order, in[p] = append(order, p), slices.DeleteFunc(there, func(x *Task) bool { return x.ID == t.ID })
			}
		}
		in[p] = append(in[p], t)
	}
	order = append(fresh, order...)
	out := make([]planned, len(order))
	for i, p := range order {
		out[i] = planned{path: p, owner: owner, tasks: in[p], stays: p == closedIn(s.Dir(owner)), closed: true}
	}
	return emptiesLast(out), nil
}

// emptiesLast: files, those that keep a task before those left without
// one, in their order otherwise: a file whose tasks were deleted goes
// once every file that gains one is written.
func emptiesLast(files []planned) []planned {
	empty := func(f planned) int { return 1 - min(len(f.tasks), 1) }
	slices.SortStableFunc(files, func(a, b planned) int { return cmp.Compare(empty(a), empty(b)) })
	return files
}

// writeLocked writes the open tasks and, withClosed, every closed task,
// each into its owner's files (plan); the paths written. It is refused
// whole, before anything of it is written, where user doesn't write in a
// space whose files it changes (mayWritePlanned). The rule of every
// task write: **one that fails part way leaves a task in two files at
// worst, never in none** (writePlanned); a task's files go only
// where a file of the task was written (note, moved, CommitFiles); and
// only files whose tasks change are written, closed ones only of those
// the write read (scope), so an ordinary edit reads and writes its own
// file alone.
func (s *Store) writeLocked(user asker.Asker, active, closed []*Task, withClosed bool) ([]string, error) {
	files, err := s.plan(user, active, closed, withClosed)
	var owners []Owner
	var writes []string
	if err == nil {
		files, owners, writes, err = s.mayWritePlanned(user, files)
	}
	if err != nil {
		return nil, err
	}
	// The leftovers of the files it writes caught up first (CatchUp). Not
	// when the write in progress holds view already (an operation that
	// wrote a registry or re-pointed links first): readers would wait for
	// git, and a file it rewrote already would be committed in another's
	// name; such a write commits what a file held before with its own change.
	if s.CatchUp != nil && !s.held {
		s.CatchUp(writes)
	}
	return s.writePlanned(files, slices.Concat(active, closed), false, len(owners) > 1)
}

// writePlanned writes files as planned, those whose tasks change (reformat:
// also those in another format), and returns the paths written and
// removed; tasks: every task the write files. First each file is written
// with what it gains and still with what it holds that goes to another
// file, then those to their plan alone: so a task is in its new file
// before it leaves its old one, between two spaces, a list's open file
// and its closed one, two months, even where two files swap tasks. A file
// that can't be read refuses the write when it comes to it: what it holds
// is not known. Durable where the write changes the files of more than
// one owner (a task made private, moved to another list or space): every
// file is then synced to disk in that order, a removed one's folder too,
// so that a crash of the host never keeps the task in the file of those
// who are no longer to see it once its new file is lost. Where synced
// (ZONE_SYNC) each file's bytes are synced anyway: the order is then kept
// by one sync of the written files' folders (atomicfile.SyncDirs) before
// the first file loses a task, none where no task leaves its file (a tag
// on two owners' tasks), and the write's Land syncs the rest.
func (s *Store) writePlanned(files []planned, tasks []*Task, reformat, durable bool) (changed []string, err error) {
	s.Hold()
	durable, beforeLoss := s.keepOrder(durable)
	goes := plannedIDs(tasks)
	var later []planned
	for _, f := range files {
		if !reformat && s.holds(f.path, f.tasks) {
			continue
		}
		old, exists, ok := s.peekFile(f.path)
		if exists && !ok {
			return changed, ErrCorrupt
		}
		here := map[string]bool{}
		for _, t := range f.tasks {
			here[t.ID] = true
		}
		var kept, rest []*Task
		for _, t := range old {
			if !here[t.ID] && goes[t.ID] {
				kept = append(kept, t)
			} else {
				rest = append(rest, t)
			}
		}
		write := f.tasks
		if len(kept) > 0 {
			later = append(later, f)
			if slices.EqualFunc(rest, f.tasks, (*Task).Same) {
				continue // it only loses tasks
			}
			write = append(slices.Clip(f.tasks), kept...)
		}
		if changed, err = s.writePlannedFile(changed, f, old, write, reformat, durable); err != nil {
			return changed, err
		}
	}
	if err := beforeLoss(later, changed); err != nil {
		return changed, err
	}
	for _, f := range later {
		if !reformat && s.holds(f.path, f.tasks) {
			continue
		}
		old, _, _ := s.peekFile(f.path)
		if changed, err = s.writePlannedFile(changed, f, old, f.tasks, reformat, durable); err != nil {
			return changed, err
		}
	}
	return changed, nil
}

// keepOrder: how writePlanned keeps a write between owners in order
// (durable): each file written durably where not synced; where synced
// (ZONE_SYNC) none, and beforeLoss syncs the folders of the files changed
// so far (atomicfile.SyncDirs) where a file is then to lose a task (later
// not empty). beforeLoss does nothing for a write that isn't durable.
func (s *Store) keepOrder(durable bool) (fileDurable bool, beforeLoss func(later []planned, changed []string) error) {
	inOrder := durable && s.synced()
	return durable && !inOrder, func(later []planned, changed []string) error {
		if !inOrder || len(later) == 0 || len(changed) == 0 {
			return nil
		}
		return atomicfile.SyncDirs(s.Root(), changed...)
	}
}

// plannedIDs: the IDs of tasks, as a set.
func plannedIDs(tasks []*Task) map[string]bool {
	ids := map[string]bool{}
	for _, t := range tasks {
		ids[t.ID] = true
	}
	return ids
}

// mayWritePlanned: user may write the files of each owner whose files
// (planned) the write changes (MayWrite; due says which do), asked before
// any of them is written: a write that would change one of a space user
// doesn't write in is refused whole, and one that leaves it as it is (a
// change of their own tasks, where they also read another's) is not. The
// files of such a space that the write would only refile or reformat
// (refiledOnly: a closed task of a month that ended, a file edited by
// hand) are left as they are, out of the files returned to be written;
// the owners whose files are, those asked; writes: the paths of their
// files the write changes, which it is to write.
func (s *Store) mayWritePlanned(user asker.Asker, files []planned) ([]planned, []Owner, []string, error) {
	var owners []Owner
	var written []planned
	for _, f := range files {
		if s.holds(f.path, f.tasks) {
			continue
		}
		raw, rerr := os.ReadFile(f.path)
		if _, write, err := due(f, raw, rerr, f.tasks, false); err != nil {
			return nil, nil, nil, err
		} else if write {
			written = append(written, f)
			if !slices.Contains(owners, f.owner) {
				owners = append(owners, f.owner)
			}
		}
	}
	asked := owners[:0]
	for _, o := range owners {
		if s.mayWrite(user, o) != nil && s.refiledOnly(o, files) {
			files = slices.DeleteFunc(files, func(f planned) bool { return f.owner == o })
		} else {
			asked = append(asked, o)
		}
	}
	var writes []string
	for _, f := range written {
		if slices.Contains(asked, f.owner) {
			writes = append(writes, f.path)
		}
	}
	return files, asked, writes, s.mayWrite(user, asked...)
}

// refiledOnly: owner's files (planned) are to hold the tasks they hold
// now, each as it is: its open files each the same tasks in the same
// order, its closed ones together the same tasks, wherever each is filed.
// False where one can't be read or a task is in two of them now.
func (s *Store) refiledOnly(owner Owner, files []planned) bool {
	now, to := map[string]*Task{}, map[string]*Task{}
	for _, f := range files {
		if f.owner != owner {
			continue
		}
		kept, exists, ok := s.peekFile(f.path)
		if exists && !ok || !f.closed && !slices.EqualFunc(kept, f.tasks, (*Task).Same) {
			return false
		}
		for _, t := range kept {
			if now[t.ID] != nil {
				return false
			}
			now[t.ID] = t
		}
		for _, t := range f.tasks {
			to[t.ID] = t
		}
	}
	return maps.EqualFunc(now, to, (*Task).Same)
}

// mayWrite: MayWrite, refused where it isn't set.
func (s *Store) mayWrite(user asker.Asker, owners ...Owner) error {
	if s.MayWrite == nil {
		return errors.New("tasks: nobody may write the task files")
	}
	return s.MayWrite(user, owners...)
}

// due: what writing the file f with tasks does, where it holds raw (rerr:
// why it couldn't be read): write is false where it does nothing, and
// text "" where it removes the file (planned: it is to hold none).
func due(f planned, raw []byte, rerr error, tasks []*Task, reformat bool) (text string, write bool, err error) {
	switch {
	case len(tasks) == 0 && !f.stays:
		return "", rerr == nil, nil
	case errors.Is(rerr, os.ErrNotExist) && len(tasks) == 0 && !f.create:
		return "", false, nil // no file for no tasks
	}
	if text, err = taskmodel.Encode(tasks); err != nil {
		return "", false, err
	}
	same := rerr == nil && (string(raw) == text || f.closed && !reformat && sameTasks(raw, text))
	return text, !same, nil
}

// writePlannedFile writes the file f with tasks, where it held old
// (peekFile's), unless it holds them already, or removes it where it is
// to hold none (planned); changed with its path when it did. Durable: the
// file written durably (writeTasks), or its folder synced after its
// removal, as well as it can be, as atomicfile syncs one after a rename.
func (s *Store) writePlannedFile(changed []string, f planned, old, tasks []*Task, reformat, durable bool) ([]string, error) {
	raw, rerr := os.ReadFile(f.path)
	text, write, err := due(f, raw, rerr, tasks, reformat)
	if err != nil {
		return changed, err
	}
	if len(tasks) == 0 && !f.stays {
		if write && os.Remove(f.path) == nil {
			s.forget(f.path)
			s.note(f.path, old, nil)
			changed = appendNew(changed, f.path)
			if durable {
				if dir, err := os.Open(filepath.Dir(f.path)); err == nil {
					_ = atomicfile.SyncFile(dir)
					_ = dir.Close()
				}
			}
		}
		_ = os.Remove(filepath.Dir(f.path)) // a list's folder, when nothing else is in it
		return changed, nil
	}
	if !write {
		return changed, nil
	}
	if err := s.writeFile(f.path, tasks, text, durable); err != nil {
		return changed, err
	}
	s.note(f.path, old, f.tasks)
	return appendNew(changed, f.path), nil
}

// appendNew: paths with each of more that isn't among them yet.
func appendNew(paths []string, more ...string) []string {
	for _, p := range more {
		if !slices.Contains(paths, p) {
			paths = append(paths, p)
		}
	}
	return paths
}

// sameTasks: a file holds the tasks text has, whatever its format.
func sameTasks(raw []byte, text string) bool {
	tasks, ok := taskmodel.Parse(raw)
	if !ok {
		return false
	}
	have, err := taskmodel.Encode(tasks)
	return err == nil && have == text
}

// CommitFiles commits the task files a write changed, by user, naming the
// tasks it changed (Touched), with what went along with the tasks it filed
// under another owner (Carry); sha: that commit (Commit), "" for none. err:
// a commit git refused (a hook, a stale lock), Commit's error: the files
// stay as written, as a page's do when its commit fails.
func (s *Store) CommitFiles(user asker.Asker, message string, changed []string) (sha string, err error) {
	if moved := s.moved(); len(moved) > 0 && s.Carry != nil && len(changed) > 0 {
		changed = append(changed, s.Carry(moved)...) // before readers see the tasks where they went
	}
	s.Release()
	touched := s.Touched()
	if len(changed) > 0 {
		sha, err = s.Commit(user.Name, message, touched, changed...)
	}
	return sha, err
}

// WriteOpenLocked writes the open tasks (each into its owner's file),
// committed by user; also: files written with them (a list's registry)
// that belong in that commit.
func (s *Store) WriteOpenLocked(user asker.Asker, tasks []*Task, message string, also ...string) error {
	if err := s.mayWrite(user); err != nil {
		return err
	}
	changed, err := s.writeLocked(user, tasks, nil, false)
	_, cerr := s.CommitFiles(user, message, append(changed, also...))
	return writeOrCommitErr(err, cerr)
}

// writeOrCommitErr: a write's error, else its commit's: a write that failed
// part way says that, not only that its commit failed too (which the log
// says).
func writeOrCommitErr(write, commit error) error {
	if write != nil {
		return write
	}
	return commit
}

// WriteBothLocked writes the open tasks and every closed task (filed by
// owner and month) in one commit, by user; also: files written with them
// (the lists' registries) that belong in that commit.
func (s *Store) WriteBothLocked(user asker.Asker, active, closed []*Task, message string, also ...string) error {
	_, err := s.WriteBothCommitted(user, active, closed, message, also...)
	return err
}

// WriteBothCommitted: WriteBothLocked, and the commit it made (CommitFiles).
func (s *Store) WriteBothCommitted(user asker.Asker, active, closed []*Task, message string, also ...string) (sha string, err error) {
	if err := s.mayWrite(user); err != nil {
		return "", err
	}
	changed, err := s.writeLocked(user, active, closed, true)
	sha, cerr := s.CommitFiles(user, message, append(changed, also...))
	return sha, writeOrCommitErr(err, cerr)
}
