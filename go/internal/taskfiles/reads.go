// Reading tasks: what a user sees, and what a write reads first.

package taskfiles

import (
	"cmp"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"zonewiki/internal/asker"
	"zonewiki/internal/oplog"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// ---- reading what a user sees ----

// ReadOpenStrict: the open tasks user sees, read for a write (under
// Lock: the write rests on its read, writeRead); refs: those the write is
// about. ErrCorrupt where one of them isn't there and a folder couldn't be
// listed, or a place of user's is left out untold (hiddenElsewhere): it may
// be in that one.
func (s *Store) ReadOpenStrict(user asker.Asker, refs ...taskmodel.TaskRef) ([]*Task, error) {
	r := s.beginReadByID(user)
	tasks, err := s.readOpenFor(r)
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(r.owners, func(o Owner) bool { return r.folders[o].failed != nil }) {
		if len(notAmong(refs, tasks)) > 0 {
			return nil, ErrCorrupt
		}
	}
	if err := s.hiddenElsewhere(r, refs, tasks); err != nil {
		return nil, err
	}
	s.read = r
	return tasks, nil
}

// readOpenFor: ReadOpenStrict's read of r's owners.
func (s *Store) readOpenFor(r *writeRead) ([]*Task, error) {
	var err error
	tasks := eachOwner(r.owners, func(o Owner) []*Task {
		err = cmp.Or(err, s.baseOwner(r, o, false))
		l, e := s.openStrict(o, r.folders[o].dirs)
		err = cmp.Or(err, e)
		return l
	})
	return tasks, err
}

// readOpen: the open tasks user sees (shared and their own); not one whose
// newer copy is in a closed file of its owner's (twice). whole: OpenWhole's.
func (s *Store) readOpen(user asker.Asker) (tasks []*Task, whole bool) {
	whole = true
	tasks = eachOwner(s.Owners(user), func(o Owner) []*Task {
		tasks, read := s.openOf(user, o)
		whole = whole && read
		if two := s.twice(user, o); two != nil {
			tasks = slices.DeleteFunc(tasks, func(t *Task) bool { return two[t.ID] })
		}
		return tasks
	})
	return tasks, whole
}

// openNewer: of a current closed file's tasks (closed.json) of owner's,
// the one whose newer copy is in an open file (twice).
func openNewer(two map[string]bool, path string, t *Task) bool {
	if two == nil || filepath.Base(path) != "closed.json" {
		return false
	}
	closedWins, ok := two[t.ID]
	return ok && !closedWins
}

// readArchived: the archived tasks (earlier months') of owners, as who sees them.
func (s *Store) readArchived(who asker.Asker, owners []Owner) []*Task {
	return eachOwner(owners, ofWho(who, s.archivedOf))
}

// ofWho: read as who, for eachOwner; not whether it read all.
func ofWho(who asker.Asker, read func(who asker.Asker, owner Owner) ([]*Task, bool)) func(Owner) []*Task {
	return func(owner Owner) []*Task {
		tasks, _ := read(who, owner)
		return tasks
	}
}

// OpenOf: owner's open tasks, read without the lock (the user commands,
// which have no running Zonewiki), without one whose newer copy is in a
// closed file (twice), as readOpen leaves it out; ErrCorrupt where an open
// or a current closed file or a lists folder can't be read, never "no tasks".
func (s *Store) OpenOf(owner Owner) ([]*Task, error) {
	if err := owner.Check(); err != nil {
		return nil, err
	}
	folders, err := s.taskFoldersOf(owner)
	if s.saidUnlisted(owner, folders.untold()); err != nil {
		return nil, ErrCorrupt
	}
	tasks, err := s.openStrict(owner, folders.dirs)
	if err != nil {
		return nil, err
	}
	// Unread, they may hold the newer copy of one of them, which twice wouldn't say.
	if _, err := s.readDirs(owner, folders.dirs, true, oneFile(closedIn)); err != nil {
		return nil, err
	}
	two := s.twice(Everyone, owner)
	return slices.DeleteFunc(tasks, func(t *Task) bool { return two[t.ID] }), nil
}

// readLock: the view held by a reader, so that it reads no file of a write
// between two others; readUnlock lets it go.
func (s *Store) readLock()   { s.view.RLock() }
func (s *Store) readUnlock() { s.view.RUnlock() }

// Open: the open tasks user sees, under the lock: a task made private or
// shared moves between two files, and a read between their writes would
// miss it.
func (s *Store) Open(user asker.Asker) []*Task {
	tasks, _ := s.OpenWhole(user)
	return tasks
}

// OpenWhole: Open, and whether that is all of them: false where a folder
// couldn't be listed or a file that is there, or may be, couldn't be read,
// of a place user sees (Owners); one they don't see is never looked at, so
// it is no reason to say that something is missing.
func (s *Store) OpenWhole(user asker.Asker) (tasks []*Task, whole bool) {
	s.readLock()
	defer s.readUnlock()
	return s.readOpen(user)
}

// All: every task user sees, archived ones too, one snapshot; each task of
// an owner once, its newer copy, whichever two of its files have it (unique,
// oneOfTwo). whole: as OpenWhole's.
func (s *Store) All(user asker.Asker) (tasks []*Task, whole bool) {
	s.readLock()
	defer s.readUnlock()
	open, whole := s.readOpen(user)
	open, closed := oneOfTwo(open, eachOwner(s.Owners(user), func(o Owner) []*Task {
		current, readCurrent := s.closedOf(user, o)
		archived, readArchived := s.archivedOf(user, o)
		whole = whole && readCurrent && readArchived
		return unique(append(current, archived...), s.listedOf(o))
	}))
	return append(open, closed...), whole
}

// Every: every task of every owner (Task.Owner says whose), for what keeps
// all of them and filters by user later (the search index).
func (s *Store) Every() []*Task {
	s.readLock()
	defer s.readUnlock()
	return s.EveryLocked()
}

func (s *Store) EveryLocked() []*Task {
	owners := s.EveryOwner()
	return slices.Concat(eachOwner(owners, ofWho(Everyone, s.openOf)), eachOwner(owners, ofWho(Everyone, s.closedOf)),
		s.readArchived(Everyone, owners))
}

// Find: the task id among every owner's (Task.Owner says whose; the caller
// asks who may see it), nil for none: the open and this month's closed ones
// first, the archives only for one that isn't there. Without one of that id
// as it is, one whose id is it in another case: a folder named by the id is
// that task's on a file system that ignores case (macOS, Windows), so who
// asks by it is asked about that task.
func (s *Store) Find(id string) *Task {
	s.readLock()
	defer s.readUnlock()
	owners := s.EveryOwner()
	var folded *Task
	for _, read := range []func() []*Task{
		func() []*Task { return eachOwner(owners, ofWho(Everyone, s.openOf)) },
		func() []*Task { return eachOwner(owners, ofWho(Everyone, s.closedOf)) },
		func() []*Task { return s.readArchived(Everyone, owners) },
	} {
		for _, t := range read() {
			if t.ID == id {
				return t
			}
			if folded == nil && strings.EqualFold(t.ID, id) {
				folded = t
			}
		}
	}
	return folded
}

// FindStrict: Find read as a write reads (readOwnerStrict): where a task
// file or a lists folder can't be read, an id not found is ErrCorrupt,
// never "no task", for what an absent task lets through. A task of exactly
// that id in the files of another owner, all of whose files are read, is
// found all the same: one space that can't be read keeps no other space's
// tasks from their readers. Of two owners' tasks of one id it is the first in EveryOwner's
// order whose files can be read, as its own (Task.Owner).
func (s *Store) FindStrict(id string) (*Task, error) {
	s.readLock()
	defer s.readUnlock()
	tasks, err := s.everyRead()
	t := pickID(tasks, id)
	if err != nil && (t == nil || t.ID != id) {
		return nil, err
	}
	return t, nil
}

// FindInEach: which of owners have a task of exactly the id, in their
// order, all read as a write reads (readOwnerStrict) in one view, so a task
// on its way from one to another is never in neither; between the two
// commits of its move it is in both. unread: the files of one of them can't
// be read, which may have it too; it is not among found.
func (s *Store) FindInEach(owners []Owner, id string) (found []Owner, unread bool) {
	s.readLock()
	defer s.readUnlock()
	for _, o := range owners {
		open, closed, err := s.readOwnerStrict(o)
		is := func(t *Task) bool { return t.ID == id }
		switch {
		case err != nil:
			unread = true
		case slices.ContainsFunc(open, is) || slices.ContainsFunc(closed, is):
			found = append(found, o)
		}
	}
	return found, unread
}

// pickID: of tasks the first of the id, else the first whose id is it in
// another case, nil for none.
func pickID(tasks []*Task, id string) *Task {
	var folded *Task
	for _, t := range tasks {
		if t.ID == id {
			return t
		}
		if folded == nil && strings.EqualFold(t.ID, id) {
			folded = t
		}
	}
	return folded
}

// FindEachStrict: the task of each of ids, as FindStrict finds it where
// every file can be read, the task files read once for all of them: by id
// (an id found in no case is absent). Unlike FindStrict it fails whole
// where one can't be: a caller would take a task that couldn't be read
// for gone. No ids reads nothing.
func (s *Store) FindEachStrict(ids []string) (map[string]*Task, error) {
	if len(ids) == 0 {
		return map[string]*Task{}, nil
	}
	s.readLock()
	defer s.readUnlock()
	tasks, err := s.everyStrict()
	if err != nil {
		return nil, err
	}
	found := map[string]*Task{}
	for _, id := range ids {
		if t := pickID(tasks, id); t != nil {
			found[id] = t
		}
	}
	return found, nil
}

// EveryStrict: Every read as a write reads (ErrCorrupt where a task file
// or a lists folder can't be read), for what a task's absence lets
// through (a removed user's name free to a stranger).
func (s *Store) EveryStrict() ([]*Task, error) {
	s.readLock()
	defer s.readUnlock()
	return s.everyStrict()
}

// everyStrict: every owner's open tasks, then their closed ones (the
// archives too), each owner's read by readOwnerStrict.
func (s *Store) everyStrict() ([]*Task, error) {
	tasks, err := s.everyRead()
	if err != nil {
		return nil, err
	}
	return tasks, nil
}

// everyRead: everyStrict's tasks of the owners whose files can all be
// read, with the first error of the others: a task that isn't among them
// may be in a file that wasn't read.
func (s *Store) everyRead() ([]*Task, error) {
	return s.readEachStrict(s.EveryOwner())
}

// readEachStrict: everyRead of these owners alone.
func (s *Store) readEachStrict(owners []Owner) (tasks []*Task, err error) {
	var open, closed []*Task
	for _, o := range owners {
		a, c, unread := s.readOwnerStrict(o)
		if unread != nil {
			if err == nil {
				err = unread
			}
			continue
		}
		open, closed = append(open, a...), append(closed, c...)
	}
	return slices.Concat(open, closed), err
}

// IDTaken: TakenLocked of one id, for a caller that doesn't hold the lock.
func (s *Store) IDTaken(id string) (bool, error) {
	s.readLock()
	defer s.readUnlock()
	taken, err := s.TakenLocked([]string{id})
	return taken[id], err
}

// TakenLocked: those of ids that some owner's task has, in any case, a
// closed private space's too (IDsLocked), the task files read once for all
// of them. With the error of an owner whose files can't be read, where
// there is one: then whether the others are free can't be told.
func (s *Store) TakenLocked(ids []string) (taken map[string]bool, err error) {
	tasks, err := s.everyIDsTasks()
	taken = map[string]bool{}
	for _, id := range ids {
		if pickID(tasks, id) != nil {
			taken[id] = true
		}
	}
	return taken, err
}

// everyIDsTasks: the tasks whose ids are taken, for their ids alone:
// everyRead's and those of the closed spaces (ClosedSpaces), which have
// them again once opened. The owners are asked once for both: a space
// opened or closed in between is in one of them. With the first error, as everyRead's, also where
// which closed spaces there are can't be told.
func (s *Store) everyIDsTasks() ([]*Task, error) {
	every := s.EveryOwner()
	tasks, err := s.readEachStrict(every)
	if s.ClosedSpaces == nil {
		return tasks, err
	}
	owners, untold := s.ClosedSpaces(every)
	if untold != nil {
		oplog.Logf("the closed spaces' task files can't be told: %v", untold)
		return tasks, ErrCorrupt
	}
	closed, unread := s.readEachStrict(owners)
	if err == nil {
		err = unread
	}
	return append(tasks, closed...), err
}

// IDsLocked: the ids of every owner's tasks, a closed private space's too
// (everyIDsTasks), in lower case, so an imported task never
// takes one another file has, in any case (their files' folders would be
// one on a file system that ignores case): look an id up in lower case.
// Read strictly, wiki-wide: where a file of any owner can't be read, which
// ids are free can't be told (ErrCorrupt).
func (s *Store) IDsLocked() (map[string]bool, error) {
	tasks, err := s.everyIDsTasks()
	if err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, t := range tasks {
		ids[strings.ToLower(t.ID)] = true
	}
	return ids, nil
}

// ClosedYears: the years whose Closed view (closedOfYear) has a task that in
// takes, newest first; this year always. whole: as OpenWhole's, so false
// where a year may be missing.
func (s *Store) ClosedYears(user asker.Asker, in func(*Task) bool) (newestFirst []string, whole bool) {
	current := s.CurrentYear()
	s.readLock()
	defer s.readUnlock()
	years := map[string]bool{} // those a file read may have a task of
	whole = true
	for _, o := range s.Owners(user) {
		dirs, listed := s.dirs(user, o)
		whole = whole && listed
		for _, d := range dirs {
			read := s.lookAt(closedIn(d), o, func(t *Task) { years[pastYearOf(t, current)] = true })
			archives, err := s.archivesRead(d)
			whole = whole && read && err == nil
			for _, p := range archives {
				years[archiveYear(p)] = true
			}
		}
	}
	delete(years, "") // this year's
	maps.DeleteFunc(years, func(year string, _ bool) bool {
		tasks, read := s.closedOfYear(user, year)
		whole = whole && read
		return !slices.ContainsFunc(tasks, in)
	})
	years[current] = true
	newestFirst = slices.Sorted(maps.Keys(years))
	slices.Reverse(newestFirst)
	return newestFirst, whole
}

// ---- reading for a write ----

// writeRead: what the write in progress read, which is all it may change:
// **a write empties, removes or replaces only what it read itself.** Its
// plan goes by the one listing the read made of each space, never by another:
// a listing that fails, or that shows a file made since, would have files
// planned whose tasks nobody read. No cache: only the write asks it.
type writeRead struct {
	owners  []Owner               // those read, in Owners' order
	folders map[Owner]taskFolders // each one's only listing
	based   map[Owner]bool        // those user writes for, whose files were looked at as they were read (baseOwner)
	untold  bool                  // a place of the user's may be missing from owners (Places; a read by id alone asks: beginReadByID)
	every   bool                  // every closed file was read
	closed  []closedFile          // else those read, in the order read
	spent   bool                  // the read failed, or its write landed: nothing may rest on it
}

// newRead: owners' folders, listed for a read by user; why one couldn't be
// goes to the log once (saidUnlisted).
func (s *Store) newRead(user asker.Asker, owners []Owner) *writeRead {
	r := &writeRead{owners: owners, folders: map[Owner]taskFolders{}, based: map[Owner]bool{}}
	for _, o := range owners {
		r.folders[o], _ = s.taskFoldersOf(o)
		s.saidUnlisted(o, r.folders[o].untold())
		r.based[o] = s.mayWrite(user, o) == nil
	}
	return r
}

// beginRead: newRead for the write in progress, which has nothing to rest on
// until all of it is read: whoever reads sets Store.read then.
func (s *Store) beginRead(user asker.Asker, owners []Owner) *writeRead {
	s.read = &writeRead{spent: true}
	return s.newRead(user, owners)
}

// beginReadByID: beginRead of all user's places, for a read of the tasks of
// given ids, which goes by whether one was left out untold (hiddenElsewhere).
func (s *Store) beginReadByID(user asker.Asker) *writeRead {
	owners, untold := s.Places(user)
	r := s.beginRead(user, owners)
	r.untold = untold
	return r
}

// notAmong: those of refs that name none of tasks.
func notAmong(refs []taskmodel.TaskRef, tasks []*Task) []taskmodel.TaskRef {
	missing := taskmodel.TaskRefs{}
	for _, ref := range refs {
		missing[ref] = true
	}
	for _, t := range tasks {
		missing.Drop(t.ID, t.Owner)
	}
	return slices.Collect(maps.Keys(missing))
}

// hiddenElsewhere: ErrCorrupt where one of refs isn't among found, what the
// read r found, and may be a task's in a place r left out untold: some task
// has it, or the ids can't all be told. The two are one answer, so it doesn't
// say which. nil where no task has it, which is gone for certain, and where
// one of r's own owners has it (closed, for a read of the open ones): that is
// no place left out. A reference to a copy goes by r's own places alone: in
// one of those it is gone for certain, in any other it is ErrCorrupt, whether
// a task has it or not, as the answer would tell a copy the user doesn't see.
func (s *Store) hiddenElsewhere(r *writeRead, refs []taskmodel.TaskRef, found []*Task) error {
	if !r.untold {
		return nil
	}
	var ids []string
	for _, ref := range notAmong(refs, found) {
		if ref.Copy && !slices.Contains(r.owners, ref.Owner) {
			return ErrCorrupt
		} else if !ref.Copy {
			ids = append(ids, ref.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	tasks, err := s.everyIDsTasks()
	for _, id := range ids {
		own, other := false, false
		for _, t := range tasks {
			if strings.EqualFold(t.ID, id) {
				theirs := slices.Contains(r.owners, t.Owner)
				own, other = own || theirs, other || !theirs
			}
		}
		if !own && (other || err != nil) {
			return ErrCorrupt
		}
	}
	return nil
}

// spendRead: the files the write in progress read aren't as it read them any
// more, by its own landing: it reads again before it writes again.
func (s *Store) spendRead() {
	if s.read != nil {
		s.read = &writeRead{spent: true}
	}
}

// readToPlan: what the write in progress read, for its plan; ErrChanged
// where that is spent. One that never read is the caller's fault (errUnread):
// planned by the files there now, it would remove tasks nobody read.
func (s *Store) readToPlan() (*writeRead, error) {
	switch {
	case s.read == nil:
		return nil, errUnread
	case s.read.spent:
		return nil, ErrChanged
	}
	return s.read, nil
}

// errUnread: a task write whose tasks weren't read for it under its Lock.
var errUnread = errors.New("tasks: a write without a read for it (ReadForWriteLocked)")

// readOwnerStrict: owner's open tasks and every closed one, read for a
// write (ErrCorrupt when a file or a lists folder is unreadable), marked
// as owner's. Which folder goes to the log, not to whoever asked. The
// zero Owner is refused as itself (ErrNoOwner), no file's fault.
func (s *Store) readOwnerStrict(owner Owner) (active, closed []*Task, err error) {
	folders, _ := s.taskFoldersOf(owner)
	return s.readFoldersStrict(owner, folders)
}

// readFoldersStrict: readOwnerStrict of owner's folders as listed; of the
// closed tasks the archives' first (planClosed files each by month again).
func (s *Store) readFoldersStrict(owner Owner, folders taskFolders) (active, closed []*Task, err error) {
	if err = owner.Check(); err != nil {
		return nil, nil, err
	}
	err = folders.untold()
	if s.saidUnlisted(owner, err); err != nil {
		return nil, nil, ErrCorrupt
	}
	if active, err = s.openStrict(owner, folders.dirs); err != nil {
		return nil, nil, err
	}
	archived, err := s.readDirs(owner, folders.dirs, true, folders.archives)
	if err != nil {
		return nil, nil, err
	}
	current, err := s.readDirs(owner, folders.dirs, true, oneFile(closedIn))
	if err != nil {
		return nil, nil, err
	}
	closed = unique(append(archived, current...), s.listedOf(owner))
	for _, t := range slices.Concat(active, closed) {
		t.Owner = owner
	}
	active, closed = oneOfTwo(active, closed)
	return active, closed, nil
}

// saidUnlisted logs err, why owner's task folders can't be listed, once
// while it stays the same: every opening of a task's file reads them
// (FindStrict), and every write. nil: they can, and the next error is said
// again, so each strict read says the same one of a folder
// (taskFolders.untold).
func (s *Store) saidUnlisted(owner Owner, err error) {
	s.unlistedSaid.Lock()
	defer s.unlistedSaid.Unlock()
	if err == nil {
		delete(s.unlistedSaid.last, owner)
		return
	}
	if s.unlistedSaid.last[owner] == err.Error() {
		return
	}
	if s.unlistedSaid.last == nil {
		s.unlistedSaid.last = map[Owner]string{}
	}
	s.unlistedSaid.last[owner] = err.Error()
	oplog.Logf("task files: %v", err)
}

// saidUnread logs err, why a reader leaves out the file or folder at path,
// once while it stays so; nil: it was read, and its next failure is said.
func (s *Store) saidUnread(path string, err error) {
	if err == nil {
		s.unreadSaid.Answered(path, "")
		return
	}
	s.unreadSaid.Failed(path, "", "task files, left out of what is shown: "+path+": "+err.Error())
}

// OwnerTasksStrict: owner's open tasks and every closed one, of every
// folder of theirs, read strictly (ErrCorrupt when a file is unreadable):
// for what says whether owner holds any.
func (s *Store) OwnerTasksStrict(owner Owner) (open, closed []*Task, err error) {
	return s.readOwnerStrict(owner)
}

// ReadForWriteLocked: the open tasks and every closed task user sees
// (shared and their own), read for a write.
func (s *Store) ReadForWriteLocked(user asker.Asker) (active, closed []*Task, err error) {
	return s.readForWrite(user, s.Owners(user))
}

// readForWrite: the open tasks and every closed task of owners, of
// user's, read for a write (ReadForWriteLocked).
func (s *Store) readForWrite(user asker.Asker, owners []Owner) (active, closed []*Task, err error) {
	r := s.beginRead(user, owners)
	if active, closed, err = s.readEveryFor(r); err != nil {
		return nil, nil, err
	}
	s.read = r
	return active, closed, nil
}

// readEveryFor: readForWrite's read of r's owners.
func (s *Store) readEveryFor(r *writeRead) (active, closed []*Task, err error) {
	r.every = true
	active, closed = []*Task{}, []*Task{}
	for _, o := range r.owners {
		if err := s.baseOwner(r, o, true); err != nil {
			return nil, nil, err
		}
		a, c, err := s.readFoldersStrict(o, r.folders[o])
		if err != nil {
			return nil, nil, err
		}
		active, closed = append(active, a...), append(closed, c...)
	}
	return active, closed, nil
}

// baseOwner: the files of owner's that a read for a write reads (each
// folder's open file and, withClosed, its closed ones and archives), each
// looked at before it is read (basisPeek): the write rests on what was
// there before the caller's read, so a hand edit made after it refuses the
// write (ErrChanged), never overwritten. One that can't be looked at
// refuses the write here (ErrCorrupt), rather than being based later on a
// look that succeeds after a hand edit.
func (s *Store) baseOwner(r *writeRead, owner Owner, withClosed bool) error {
	if !r.based[owner] {
		return nil // a space who only reads: the write leaves its files as they are
	}
	var files []closedFile
	if withClosed {
		var err error
		if files, err = r.everyClosed(owner); err != nil {
			return err
		}
	}
	for _, d := range r.folders[owner].dirs {
		files = append(files, closedFile{openIn(d), owner})
	}
	for _, f := range files {
		if _, err := s.basisPeek(f.path); err != nil {
			return err
		}
	}
	return nil
}

// ReadTaskForWriteLocked: what a write of the one task ref needs
// (ReadTasksForWriteLocked with that one).
func (s *Store) ReadTaskForWriteLocked(user asker.Asker, ref taskmodel.TaskRef) (active, closed []*Task, err error) {
	return s.ReadTasksForWriteLocked(user, taskmodel.TaskRefs{ref: true})
}

// ReadTasksForWriteLocked: what a write of the tasks refs needs: the open
// tasks user sees and, of the closed ones, those of the files that hold one
// of the tasks (none when they are all open, or when no file has them). A
// change of tasks then reads and copies their own files, not every closed
// task of the wiki's years; the write that follows (WriteBothLocked) writes
// whole only the closed files read here, and reads any other it has to put
// a task into (planClosed).
//
// An id that no file has is no task's only where every file could be told:
// beside a folder that couldn't be listed, or a closed file that is there and
// can't be read or is a link, or where a place of user's is left out untold
// and the id may be a task's there (hiddenElsewhere), it is ErrCorrupt, to be
// tried again, so no delete answers "done" for a task nobody looked for. A
// list's folder that is a link is none of Zonewiki's: what it leads to is no
// task here.
func (s *Store) ReadTasksForWriteLocked(user asker.Asker, refs taskmodel.TaskRefs) (active, closed []*Task, err error) {
	r := s.beginReadByID(user)
	if active, closed, err = s.readTasksFor(r, refs); err != nil {
		return nil, nil, err
	}
	if err := s.hiddenElsewhere(r, slices.Collect(maps.Keys(refs)), slices.Concat(active, closed)); err != nil {
		return nil, nil, err
	}
	s.read = r
	return active, closed, nil
}

// readTasksFor: ReadTasksForWriteLocked's read of r's owners.
func (s *Store) readTasksFor(r *writeRead, refs taskmodel.TaskRefs) (active, closed []*Task, err error) {
	active, closed, err = s.readTheirFiles(r, refs)
	if err != nil || !s.filesNow(r, refs, active, closed) {
		return active, closed, err
	}
	// Closed tasks that wait to be filed (a month has ended) beside those
	// asked for: this write reads everything and files them; the next one
	// reads its own files again. Where not everything can be told or read
	// they wait on, and the write goes by its own: a damaged archive stops no
	// write that doesn't need it.
	open, every, err := s.readEveryFor(r)
	if err == nil {
		err = s.asLooked(r, refs, every)
	}
	if errors.Is(err, ErrCorrupt) {
		r.every = false
		return active, closed, nil
	}
	return open, every, err
}

// readTheirFiles: readTasksFor's read of the open tasks and of the closed
// files that hold one of refs.
func (s *Store) readTheirFiles(r *writeRead, refs taskmodel.TaskRefs) (active, closed []*Task, err error) {
	if active, err = s.readOpenFor(r); err != nil {
		return nil, nil, err
	}
	l := &closedLook{s: s, r: r, refs: refs, closed: []*Task{}, left: maps.Clone(refs)} // an id counts once, wherever else it is too
	for _, t := range active {
		l.left.Drop(t.ID, t.Owner)
	}
	// Closed ones: this month's files first, each that holds one of the
	// tasks, open or not (a write that stopped between a task's open file
	// and its closed one left it in both: oneOfTwo keeps one, and this
	// write leaves it in one file); then the archives, the newest first
	// (what is changed is mostly what was closed lately), until each task
	// is found.
	current := r.current(r.owners...)
	if err := l.look(current, false); err != nil {
		return nil, nil, err
	}
	if len(l.left) > 0 {
		archives, untold := r.archivesOf(current)
		if err := l.look(archives, true); err != nil {
			return nil, nil, err
		}
		if len(l.left) > 0 && (untold != nil || l.unread) {
			return nil, nil, ErrCorrupt
		}
	}
	active, closed = oneOfTwo(active, l.closed)
	return active, closed, nil
}

// filesNow: a closed task waits to be filed (unfiledIn) in a store that has
// one of refs, of the tasks read for them, and all files of r's owners can be
// told. One in another store waits for a write there, or a start: filed here
// it would make this a write of two stores, which can stop between them.
func (s *Store) filesNow(r *writeRead, refs taskmodel.TaskRefs, read ...[]*Task) bool {
	if slices.ContainsFunc(r.owners, func(o Owner) bool { return r.folders[o].untold() != nil }) {
		return false
	}
	theirs := map[storage.StoreKey]bool{}
	for _, t := range slices.Concat(read...) {
		if refs.Has(t.ID, t.Owner) {
			if key, err := s.OwnerStore(t.Owner); err == nil {
				theirs[key] = true
			}
		}
	}
	return slices.ContainsFunc(r.owners, func(o Owner) bool {
		key, err := s.OwnerStore(o)
		return err == nil && theirs[key] && s.unfiledIn(o, r.folders[o].dirs)
	})
}

// readAgain: owner's tasks as the read of the write in progress gave them,
// from the files as they are now: the open ones and, withClosed, the closed
// ones of the files it read (writeRead), in the order it read them, or all of
// them. By the write's one listing, so a file is missing here only where it is
// missing from the write's plan too.
func (s *Store) readAgain(r *writeRead, owner Owner, withClosed bool) (active, closed []*Task, err error) {
	if withClosed && r.every {
		return s.readFoldersStrict(owner, r.folders[owner])
	}
	if active, err = s.openStrict(owner, r.folders[owner].dirs); err != nil {
		return nil, nil, err
	}
	for _, f := range r.closed {
		if !withClosed || f.owner != owner {
			continue
		}
		tasks, err := s.ReadStrict(f.path)
		if err != nil {
			return nil, nil, err
		}
		closed = append(closed, tasks...)
	}
	for _, t := range slices.Concat(active, closed) {
		t.Owner = owner
	}
	active, closed = oneOfTwo(active, closed)
	return active, closed, nil
}

// asLooked: closed (ReadForWriteLocked's, owner by owner) with the owners in
// the order a look for refs (closedLook: this month's files, then the
// archives, the newest first) meets one of refs in a file of theirs, so that
// a write by an id takes the same one of two owners' tasks whether or not a
// closed task waits to be filed. An owner's own tasks keep their order, which
// is that of their files: one changed would be written, and nobody asked for
// it. (So for several at once it is the owner met first with any of them.)
func (s *Store) asLooked(r *writeRead, refs taskmodel.TaskRefs, closed []*Task) error {
	files, err := r.everyClosed(r.owners...)
	if err != nil {
		return err
	}
	at := map[Owner]int{} // the first file of an owner's with one of refs, below 0: an owner with none comes last
	for i, f := range files {
		s.lookAt(f.path, f.owner, func(t *Task) {
			if at[f.owner] == 0 && refs.Has(t.ID, f.owner) {
				at[f.owner] = i - len(files)
			}
		})
	}
	slices.SortStableFunc(closed, func(a, b *Task) int { return cmp.Compare(at[a.Owner], at[b.Owner]) })
	return nil
}

// closedFile: a file of closed tasks and whose they are.
type closedFile struct {
	path  string
	owner Owner
}

// current: this month's files of closed tasks of owners, each list's.
func (r *writeRead) current(owners ...Owner) []closedFile {
	var current []closedFile
	for _, o := range owners {
		for _, d := range r.folders[o].dirs {
			current = append(current, closedFile{closedIn(d), o})
		}
	}
	return current
}

// everyClosed: every file of closed tasks of owners: current, then archivesOf.
func (r *writeRead) everyClosed(owners ...Owner) ([]closedFile, error) {
	files := r.current(owners...)
	archives, err := r.archivesOf(files)
	return append(files, archives...), err
}

// archivesOf: the archives beside the files current, the newest first; with
// ErrCorrupt (newRead logged why) where not all of them can be told
// (taskFolders.archives), never "no archives".
func (r *writeRead) archivesOf(current []closedFile) ([]closedFile, error) {
	var archives []closedFile
	var untold error
	for _, f := range current {
		in, err := r.folders[f.owner].archives(filepath.Dir(f.path))
		if err != nil {
			untold = ErrCorrupt
		}
		for _, p := range in {
			archives = append(archives, closedFile{p, f.owner})
		}
	}
	sort.SliceStable(archives, func(i, j int) bool { return filepath.Base(archives[i].path) > filepath.Base(archives[j].path) })
	return archives, untold
}

// closedLook: ReadTasksForWriteLocked's look for the tasks refs among the
// closed ones: those not found so far (left), the closed tasks read, and whether a file
// that is there couldn't be read (unread): what it holds isn't known.
type closedLook struct {
	s      *Store
	r      *writeRead
	refs   taskmodel.TaskRefs
	left   taskmodel.TaskRefs
	closed []*Task
	unread bool
}

// look: the files that hold one of the tasks read whole into l.closed and
// the write's (writeRead.closed); of archives, only until each task is found, and only
// those that hold one not found yet.
func (l *closedLook) look(files []closedFile, archive bool) error {
	for _, f := range files {
		if archive && len(l.left) == 0 {
			break
		}
		wanted := l.refs
		if archive {
			wanted = l.left
		}
		kept, at, exists, ok := l.s.peekFileAt(f.path)
		l.unread = l.unread || exists && !ok
		if !ok || !slices.ContainsFunc(kept, func(t *Task) bool { return wanted.Has(t.ID, f.owner) }) {
			continue
		}
		if err := l.restsOn(f, at); err != nil {
			return err
		}
		tasks, err := l.s.ReadStrict(f.path)
		if err != nil {
			return err
		}
		for _, t := range tasks {
			t.Owner = f.owner
			l.left.Drop(t.ID, f.owner)
		}
		l.closed = append(l.closed, tasks...)
		l.r.closed = append(l.r.closed, f)
	}
	return nil
}

// restsOn: the write rests on the look at f that found the stamp at, where
// user writes in its owner's space (baseOwner).
func (l *closedLook) restsOn(f closedFile, at storage.Stamp) error {
	if !l.r.based[f.owner] {
		return nil
	}
	rel, err := l.s.fileRel(f.path)
	if err != nil {
		return err
	}
	return l.s.based(rel, at)
}

// Unfiled: closed tasks of owner's (one of EveryOwner) wait to be filed
// (unfiledIn): what a start has to do something about (ArchiveOldClosed),
// found without reading the archives.
func (s *Store) Unfiled(owner Owner) bool {
	dirs, _ := s.dirs(Everyone, owner)
	return s.unfiledIn(owner, dirs)
}

// unfiledIn: a closed task of owner's folders dirs is not in its month's
// file: a closed.json holds a task of an earlier month. Found by a look at
// this month's files, which are parsed anyway.
func (s *Store) unfiledIn(owner Owner, dirs []string) bool {
	current, old := s.currentMonth(), false
	for _, d := range dirs {
		s.lookAt(closedIn(d), owner, func(t *Task) { old = old || pastMonthOf(t, current) != "" })
	}
	return old
}
