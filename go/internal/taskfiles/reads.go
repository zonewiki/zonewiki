// Reading tasks: what a user sees, and what a write reads first.

package taskfiles

import (
	"cmp"
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"zonewiki/internal/asker"
	"zonewiki/internal/oplog"
)

// ---- reading what a user sees ----

// ReadOpenStrict: the open tasks user sees, read for a write (under
// Lock: the write rests on its read, baseOwner).
func (s *Store) ReadOpenStrict(user asker.Asker) ([]*Task, error) {
	var err error
	tasks := eachOwner(s.Owners(user), func(o Owner) []*Task {
		err = cmp.Or(err, s.baseOwner(user, o, false))
		l, e := s.openOf(user, o, true)
		err = cmp.Or(err, e)
		return l
	})
	return tasks, err
}

// readOpen: the open tasks user sees (shared and their own); not one whose
// newer copy is in a closed file of its owner's (twice).
func (s *Store) readOpen(user asker.Asker) []*Task {
	return s.onceEach(eachOwner(s.Owners(user), func(o Owner) []*Task {
		tasks := s.lenient(user, s.openOf)(o)
		if two := s.twice(user, o); two != nil {
			tasks = slices.DeleteFunc(tasks, func(t *Task) bool { return two[t.ID] })
		}
		return tasks
	}))
}

// readClosed: the closed tasks user sees that are in closed.json: this
// month's (and, until the next write, an earlier month's); not one whose
// newer copy is in an open file of its owner's (twice).
func (s *Store) readClosed(user asker.Asker) []*Task {
	return eachOwner(s.Owners(user), func(o Owner) []*Task {
		tasks := s.lenient(user, s.closedOf)(o)
		if two := s.twice(user, o); two != nil {
			tasks = slices.DeleteFunc(tasks, func(t *Task) bool { open, ok := two[t.ID]; return ok && !open })
		}
		return tasks
	})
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
	return eachOwner(owners, s.lenient(who, s.archivedOf))
}

// lenient: read as a reader takes it: what can't be read is no task.
func (s *Store) lenient(who asker.Asker, read func(who asker.Asker, owner Owner, strict bool) ([]*Task, error)) func(Owner) []*Task {
	return func(owner Owner) []*Task {
		tasks, _ := read(who, owner, false)
		return tasks
	}
}

// OpenOf: owner's open tasks, read without the lock (the user commands,
// which have no running Zonewiki).
func (s *Store) OpenOf(owner Owner) []*Task { return s.lenient(Everyone, s.openOf)(owner) }

// Open: the open tasks user sees, under the lock: a task made private or
// shared moves between two files, and a read between their writes would
// miss it.
func (s *Store) Open(user asker.Asker) []*Task {
	s.readLock()
	defer s.readUnlock()
	return s.readOpen(user)
}

// All: every task user sees, archived ones too, one snapshot.
func (s *Store) All(user asker.Asker) []*Task {
	s.readLock()
	defer s.readUnlock()
	return s.onceEach(slices.Concat(s.readOpen(user), s.readClosed(user), s.readArchived(user, s.Owners(user))))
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
	return s.onceEach(slices.Concat(eachOwner(owners, s.lenient(Everyone, s.openOf)), eachOwner(owners, s.lenient(Everyone, s.closedOf)),
		s.readArchived(Everyone, owners)))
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
		func() []*Task { return eachOwner(owners, s.lenient(Everyone, s.openOf)) },
		func() []*Task { return eachOwner(owners, s.lenient(Everyone, s.closedOf)) },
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
		a, c, unread := s.readOwnerStrict(Everyone, o)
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

// ClosedInYear: the Closed view of one year, of the tasks user sees
// (this year's view takes tasks without a usable date too).
func (s *Store) ClosedInYear(user asker.Asker, year string) []*Task {
	current := s.CurrentYear()
	s.readLock()
	// The current file (this month's, and what has no usable date) and the
	// year's archives.
	tasks := s.readClosed(user)
	tasks = append(tasks, eachOwner(s.Owners(user), func(o Owner) []*Task {
		l, _ := s.readFiles(user, o, false, func(dir string) ([]string, error) {
			return slices.DeleteFunc(s.archivesIn(dir), func(p string) bool { return archiveYear(p) != year }), nil
		})
		return l
	})...)
	s.readUnlock()
	out := []*Task{}
	for _, t := range tasks {
		if year == current && pastYearOf(t, current) == "" || year != current && ClosedYear(t) == year {
			out = append(out, t)
		}
	}
	return out
}

// ClosedYears: the years with closed tasks user sees that in takes,
// newest first; this year always.
func (s *Store) ClosedYears(user asker.Asker, in func(*Task) bool) []string {
	current := s.CurrentYear()
	years := map[string]bool{current: true}
	s.readLock()
	for _, t := range s.readClosed(user) {
		if in(t) && pastYearOf(t, current) != "" {
			years[ClosedYear(t)] = true
		}
	}
	for _, o := range s.Owners(user) {
		for _, p := range s.archives(user, o) {
			for _, t := range s.ReadLenient(p) {
				if t.Owner = o; in(t) {
					years[archiveYear(p)] = true
					break
				}
			}
		}
	}
	s.readUnlock()
	out := slices.Sorted(maps.Keys(years))
	slices.Reverse(out)
	return out
}

// ---- reading for a write ----

// readClosedAllStrict: every closed task of owner's, the archives
// first, for a write (planClosed files each by month again).
func (s *Store) readClosedAllStrict(who asker.Asker, owner Owner) ([]*Task, error) {
	tasks, err := s.archivedOf(who, owner, true)
	if err != nil {
		return nil, err
	}
	l, err := s.closedOf(who, owner, true)
	if err != nil {
		return nil, err
	}
	return unique(append(tasks, l...), s.listedOf(owner)), nil
}

// readOwnerStrict: owner's open tasks and every closed one, read for a
// write (ErrCorrupt when a file or a lists folder is unreadable), marked
// as owner's. Which folder goes to the log, not to whoever asked. The
// zero Owner is refused as itself (ErrNoOwner), no file's fault.
func (s *Store) readOwnerStrict(who asker.Asker, owner Owner) (active, closed []*Task, err error) {
	if err = owner.Check(); err != nil {
		return nil, nil, err
	}
	_, err = s.listedDirs(owner)
	if s.saidUnlisted(owner, err); err != nil {
		return nil, nil, ErrCorrupt
	}
	if active, err = s.openOf(who, owner, true); err != nil {
		return nil, nil, err
	}
	if closed, err = s.readClosedAllStrict(who, owner); err != nil {
		return nil, nil, err
	}
	for _, t := range slices.Concat(active, closed) {
		t.Owner = owner
	}
	active, closed = oneOfTwo(active, closed)
	return active, closed, nil
}

// saidUnlisted logs err, why owner's task folders can't be listed, once
// while it stays the same: every opening of a task's file reads them
// (FindStrict). nil: they can, and the next error is said again.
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

// OwnerTasksStrict: owner's open tasks and every closed one, of every
// folder of theirs, read strictly (ErrCorrupt when a file is unreadable):
// for what says whether owner holds any.
func (s *Store) OwnerTasksStrict(owner Owner) (open, closed []*Task, err error) {
	return s.readOwnerStrict(Everyone, owner)
}

// ReadForWriteLocked: the open tasks and every closed task user sees
// (shared and their own), read for a write.
func (s *Store) ReadForWriteLocked(user asker.Asker) (active, closed []*Task, err error) {
	return s.readForWrite(user, s.Owners(user))
}

// readForWrite: the open tasks and every closed task of owners, of
// user's, read for a write (ReadForWriteLocked).
func (s *Store) readForWrite(user asker.Asker, owners []Owner) (active, closed []*Task, err error) {
	s.scope = nil
	active, closed = []*Task{}, []*Task{}
	for _, o := range owners {
		if err := s.baseOwner(user, o, true); err != nil {
			return nil, nil, err
		}
		a, c, err := s.readOwnerStrict(user, o)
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
func (s *Store) baseOwner(who asker.Asker, owner Owner, withClosed bool) error {
	if s.mayWrite(who, owner) != nil {
		return nil // a space who only reads: the write leaves its files as they are
	}
	for _, d := range s.dirs(who, owner) {
		paths := []string{openIn(d)}
		if withClosed {
			archives, err := s.archivesStrict(d)
			if err != nil {
				return err
			}
			paths = append(append(paths, closedIn(d)), archives...)
		}
		for _, p := range paths {
			if _, err := s.basisPeek(p); err != nil {
				return err
			}
		}
	}
	return nil
}

// ReadTaskForWriteLocked: what a write of the one task id needs
// (ReadTasksForWriteLocked with that one id).
func (s *Store) ReadTaskForWriteLocked(user asker.Asker, id string) (active, closed []*Task, err error) {
	return s.ReadTasksForWriteLocked(user, map[string]bool{id: true})
}

// ReadTasksForWriteLocked: what a write of the tasks ids needs: the open
// tasks user sees and, of the closed ones, those of the files that hold one
// of the tasks (none when they are all open, or when no file has them). A
// change of tasks then reads and copies their own files, not every closed
// task of the wiki's years; the write that follows (WriteBothLocked) writes
// whole only the closed files read here, and reads any other it has to put
// a task into (planClosed).
func (s *Store) ReadTasksForWriteLocked(user asker.Asker, ids map[string]bool) (active, closed []*Task, err error) {
	// Closed tasks that wait to be filed (a month has ended): this write
	// reads everything and files them,
	// as every write did; the next one reads its own files again.
	if s.unfiled(user) {
		if active, closed, err = s.ReadForWriteLocked(user); err == nil {
			err = s.asLooked(user, ids, closed)
		}
		if err != nil {
			return nil, nil, err
		}
		return active, closed, nil
	}
	s.scope = map[string]bool{}
	if active, err = s.ReadOpenStrict(user); err != nil {
		return nil, nil, err
	}
	l := &closedLook{s: s, user: user, ids: ids, closed: []*Task{}, found: map[string]bool{}} // an id counts once, wherever else it is too
	for _, t := range active {
		if ids[t.ID] {
			l.found[t.ID] = true
		}
	}
	// Closed ones: this month's files first, each that holds one of the
	// tasks, open or not (a write that stopped between a task's open file
	// and its closed one left it in both: oneOfTwo keeps one, and this
	// write leaves it in one file); then the archives, the newest first
	// (what is changed is mostly what was closed lately), until each task
	// is found.
	current := s.currentClosed(user)
	if err := l.look(current, false); err != nil {
		return nil, nil, err
	}
	if len(l.found) < len(ids) {
		archives, err := s.archivesOf(current)
		if err == nil {
			err = l.look(archives, true)
		}
		if err != nil {
			return nil, nil, err
		}
	}
	active, closed = oneOfTwo(active, l.closed)
	return active, closed, nil
}

// readAgain: owner's tasks as the read of the write in progress gave them,
// from the files as they are now: the open ones and, withClosed, the closed
// ones of the files it read (scope), in the order it met them (closedLook:
// this month's, then the archives, the newest first), or all of them.
// ErrCorrupt where one of the owner's folders can't be listed: what it holds
// would be missing here without a word.
func (s *Store) readAgain(user asker.Asker, owner Owner, withClosed bool) (active, closed []*Task, err error) {
	if withClosed && s.scope == nil {
		return s.readOwnerStrict(user, owner)
	}
	_, err = s.listedDirs(owner)
	if s.saidUnlisted(owner, err); err != nil {
		return nil, nil, ErrCorrupt
	}
	if active, err = s.openOf(user, owner, true); err != nil {
		return nil, nil, err
	}
	if withClosed {
		var paths []string
		for _, d := range s.dirs(user, owner) {
			for p := range s.scope {
				if filepath.Dir(p) == d {
					paths = append(paths, p)
				}
			}
		}
		// closed.json sorts after every closed-YYYY-MM.json.
		slices.SortStableFunc(paths, func(a, b string) int { return cmp.Compare(filepath.Base(b), filepath.Base(a)) })
		for _, p := range paths {
			tasks, err := s.ReadStrict(p)
			if err != nil {
				return nil, nil, err
			}
			closed = append(closed, tasks...)
		}
	}
	for _, t := range slices.Concat(active, closed) {
		t.Owner = owner
	}
	active, closed = oneOfTwo(active, closed)
	return active, closed, nil
}

// asLooked: closed (ReadForWriteLocked's, owner by owner) with the owners in
// the order a look for ids (closedLook: this month's files, then the
// archives, the newest first) meets one of ids in a file of theirs, so that
// a write by an id takes the same one of two owners' tasks whether or not a
// closed task waits to be filed. An owner's own tasks keep their order, which
// is that of their files: one changed would be written, and nobody asked for
// it. (So for several ids at once it is the owner met first with any of them.)
func (s *Store) asLooked(user asker.Asker, ids map[string]bool, closed []*Task) error {
	files := s.currentClosed(user)
	archives, err := s.archivesOf(files)
	if err != nil {
		return err
	}
	files = append(files, archives...)
	at := map[Owner]int{} // the first file of an owner's with one of ids, below 0: an owner with none comes last
	for i, f := range files {
		s.lookAt(f.path, f.owner, func(t *Task) {
			if ids[t.ID] && at[f.owner] == 0 {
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

// currentClosed: this month's files of closed tasks of every owner user
// sees.
func (s *Store) currentClosed(user asker.Asker) []closedFile {
	var current []closedFile
	for _, o := range s.Owners(user) {
		for _, d := range s.dirs(user, o) {
			current = append(current, closedFile{closedIn(d), o})
		}
	}
	return current
}

// archivesOf: the archives beside the files current, the newest first;
// ErrCorrupt where a folder can't be listed (archivesStrict).
func (s *Store) archivesOf(current []closedFile) ([]closedFile, error) {
	var archives []closedFile
	for _, f := range current {
		in, err := s.archivesStrict(filepath.Dir(f.path))
		if err != nil {
			return nil, err
		}
		for _, p := range in {
			archives = append(archives, closedFile{p, f.owner})
		}
	}
	sort.SliceStable(archives, func(i, j int) bool { return filepath.Base(archives[i].path) > filepath.Base(archives[j].path) })
	return archives, nil
}

// closedLook: ReadTasksForWriteLocked's look for the tasks ids among the
// closed ones: those found so far, and the closed tasks read.
type closedLook struct {
	s      *Store
	user   asker.Asker
	ids    map[string]bool
	found  map[string]bool
	closed []*Task
}

// look: the files that hold one of the tasks read whole into l.closed and
// the store's scope; of archives, only until each task is found, and only
// those that hold one not found yet.
func (l *closedLook) look(files []closedFile, archive bool) error {
	for _, f := range files {
		if archive && len(l.found) >= len(l.ids) {
			break
		}
		kept, at, _, ok := l.s.peekFileAt(f.path)
		if !ok || !slices.ContainsFunc(kept, func(t *Task) bool { return l.ids[t.ID] && (!archive || !l.found[t.ID]) }) {
			continue
		}
		if l.s.mayWrite(l.user, f.owner) == nil { // the write rests on this look (baseOwner)
			rel, err := l.s.fileRel(f.path)
			if err != nil {
				return err
			}
			if err := l.s.based(rel, at); err != nil {
				return err
			}
		}
		tasks, err := l.s.ReadStrict(f.path)
		if err != nil {
			return err
		}
		for _, t := range tasks {
			t.Owner = f.owner
			if l.ids[t.ID] {
				l.found[t.ID] = true
			}
		}
		l.closed = append(l.closed, tasks...)
		l.s.scope[f.path] = true
	}
	return nil
}

// unfiled: a closed task user sees is not in its month's file: a
// closed.json holds a task of an earlier month. Found by a look at this
// month's files, which are parsed anyway.
func (s *Store) unfiled(user asker.Asker) bool { return s.unfiledOf(user, s.Owners(user)) }

// Unfiled: the closed tasks of any of owners (of EveryOwner) wait to be
// filed (unfiled): what a start has to do something about
// (ArchiveOldClosed), found without reading the archives.
func (s *Store) Unfiled(owners []Owner) bool { return s.unfiledOf(Everyone, owners) }

func (s *Store) unfiledOf(who asker.Asker, owners []Owner) bool {
	current := s.currentMonth()
	for _, o := range owners {
		for _, d := range s.dirs(who, o) {
			old := false
			s.lookAt(closedIn(d), o, func(t *Task) { old = old || pastMonthOf(t, current) != "" })
			if old {
				return true
			}
		}
	}
	return false
}
