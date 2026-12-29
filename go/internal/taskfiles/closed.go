// Closed tasks: archiving earlier months, the closed page, counts, and
// the whole strict read.

package taskfiles

import (
	"cmp"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// ArchiveOldClosed rolls earlier months' closed tasks into their
// archives (at start; every write files by month too) of the files of
// owners (of EveryOwner: the caller leaves out those nobody may write),
// each whole, so what else a write mends in them is mended with it, one
// landing per store (StoreOf), in the keys' order, each a whole write of its
// own (archiveStore), whose commit says archived. An owner whose store can't
// be told is the error, nothing of theirs written; an unreadable file or
// lists folder is left alone (its owner's files are); a landing refused or
// taken back (nothing filed, or a task in two files at worst) is too, and
// the stores after it still land: the errors joined.
func (s *Store) ArchiveOldClosed(owners []Owner, archived commitwords.Subject) error {
	byStore := map[storage.StoreKey][]Owner{}
	var failed error
	for _, o := range owners {
		key, err := s.OwnerStore(o)
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		byStore[key] = append(byStore[key], o)
	}
	for _, key := range slices.Sorted(maps.Keys(byStore)) {
		failed = errors.Join(failed, s.archiveStore(byStore[key], archived))
	}
	return failed
}

// OwnerStore: the store owner's task files lie in (StoreOf; "" for all
// where it is nil, one store), what callers ask rather than the door.
func (s *Store) OwnerStore(owner Owner) (storage.StoreKey, error) {
	if s.StoreOf == nil {
		return "", nil
	}
	return s.StoreOf(owner)
}

// archiveStore: ArchiveOldClosed's files of owners, all of one store, as one
// landing (fileOwners), under a write lock of its own: Unlock is what
// forgets the write's touched tasks and moves, which the landing takes
// whole. A landing placed and not committed is logged.
func (s *Store) archiveStore(owners []Owner, archived commitwords.Subject) error {
	s.Lock()
	defer s.Unlock()
	tl, unread := s.fileOwners(owners, nil)
	if len(tl.writes) == 0 {
		return unread
	}
	_, err := s.landTasks(asker.User(""), archived, tl, nil)
	if errors.Is(err, storage.ErrNotCommitted) && !errors.Is(err, storage.ErrTakeBack) {
		oplog.Logf("%s: not committed, the files stay as written: %v", archived, err)
		err = nil
	}
	return errors.Join(unread, err)
}

// fileOwners: the files of owners, as read (readOwnerStrict), planned
// where each task belongs as one landing; an owner whose files can't be
// read or planned is left out, and its error joined in err. mend, where not
// nil, is handed each task first, a copy, which it may change
// (PlanFiledLocked).
func (s *Store) fileOwners(owners []Owner, mend func(*Task)) (*taskLanding, error) {
	all := &taskLanding{paths: map[string]string{}, last: map[string][]*Task{}, at: map[string]int{}}
	var failed error
	s.basis = nil
	s.spendRead() // it rested on that
	for _, o := range owners {
		tl, err := s.fileOwner(o, mend)
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		all.join(tl)
	}
	return all, failed
}

// fileOwner: owner's files, as fileOwners plans them.
func (s *Store) fileOwner(owner Owner, mend func(*Task)) (*taskLanding, error) {
	folders, _ := s.taskFoldersOf(owner)
	active, closed, err := s.readFoldersStrict(owner, folders)
	if err != nil {
		return nil, err
	}
	for _, t := range slices.Concat(active, closed) {
		if mend != nil {
			mend(t) // a copy: what the store keeps parsed is not changed
		}
	}
	r := &writeRead{owners: []Owner{owner}, folders: map[Owner]taskFolders{owner: folders}, every: true}
	files, err := s.planOwner(r, owner, active, closed, true, false)
	if err != nil {
		return nil, err
	}
	return s.writePlanned(files, slices.Concat(active, closed), false)
}

// join: o's writes after tl's, in one landing; their rels are another
// owner's, so none is named in both, and o's barriers keep its order.
func (tl *taskLanding) join(o *taskLanding) {
	n := len(tl.writes)
	tl.writes = append(tl.writes, o.writes...)
	tl.expect = append(tl.expect, o.expect...)
	for rel, i := range o.at {
		tl.at[rel] = n + i
	}
	maps.Copy(tl.paths, o.paths)
	maps.Copy(tl.last, o.last)
	tl.dropped = append(tl.dropped, o.dropped...)
	tl.replaced = o.replaced // each of all the owners planned so far (touched)
}

// RecentClosed: the closed tasks user sees of this month and the last (the
// current closed files and last month's archives): what a page view may
// read beside the open tasks (they are parsed once), where an older archive
// is never read for it.
//
// Those of them keep takes, as copies; keep looks at each without one
// (lookAt), so a page view copies the few it wants, not two months' tasks.
// whole: as OpenWhole's.
func (s *Store) RecentClosed(user asker.Asker, keep func(*Task) bool) (tasks []*Task, whole bool) {
	last := "closed-" + s.Now().AddDate(0, 0, 1-s.Now().Day()).AddDate(0, -1, 0).Format("2006-01") + ".json"
	s.readLock()
	defer s.readUnlock()
	tasks, whole = []*Task{}, true
	for _, o := range s.Owners(user) {
		two, mine := s.twice(user, o), []*Task{}
		dirs, listed := s.dirs(user, o)
		whole = whole && listed
		for _, d := range dirs {
			for _, p := range []string{closedIn(d), filepath.Join(d, last)} {
				read := s.lookAt(p, o, func(t *Task) {
					if !openNewer(two, p, t) && keep(t) {
						mine = append(mine, t.Clone())
					}
				})
				whole = whole && read
			}
		}
		tasks = append(tasks, unique(mine, s.listedOf(o))...)
	}
	return tasks, whole
}

// lookAt shows fn each task of the file at path, owner's, without copying
// what the cache keeps: a look-alike of the task whose lists and texts are
// the cache's own, so fn only reads it (and keeps none of it past the
// readers' lock). whole: the file could be read, or isn't there.
func (s *Store) lookAt(path string, owner Owner, fn func(*Task)) (whole bool) {
	_, whole = s.look(path, owner, fn)
	return whole
}

// look: lookAt, and whether the file was read, not where it isn't there.
func (s *Store) look(path string, owner Owner, fn func(*Task)) (read, whole bool) {
	tasks, exists, ok := s.peekFile(path)
	for _, t := range tasks {
		shown := *t
		shown.Owner = owner
		fn(&shown)
	}
	return ok, s.wholeRead(path, exists, ok)
}

// closedOfYear: the closed tasks of a year user sees, each task of an owner
// once, looked at without a copy (lookAt: only read them, under the readers'
// lock): what the Closed view lists, pages and counts. Of a task in two of
// the files read (closed.json, which this year's view and an earlier one's
// both read, and the year's archives) the newer copy alone counts, in its
// own year (unique); of two as new as each other the one whose list the
// registry has, else closed.json's, which every year's view reads. A copy in another year's archive isn't looked for: that
// would read every archive for one year's view; nor does one there that
// can't be read make this year less than whole (a link in its place does:
// archivesRead).
func (s *Store) closedOfYear(user asker.Asker, year string) (tasks []*Task, whole bool) {
	current := s.CurrentYear()
	whole = true
	tasks = eachOwner(s.Owners(user), func(o Owner) []*Task {
		var kept, archived []*Task
		two := s.twice(user, o)
		dirs, listed := s.dirs(user, o)
		whole = whole && listed
		for _, d := range dirs {
			read := s.lookAt(closedIn(d), o, func(t *Task) {
				if !openNewer(two, closedIn(d), t) {
					kept = append(kept, t)
				}
			})
			archives, err := s.archivesRead(d)
			whole = whole && read && err == nil
			for _, p := range archives {
				if archiveYear(p) == year {
					read := s.lookAt(p, o, func(t *Task) { archived = append(archived, t) })
					whole = whole && read
				}
			}
		}
		return unique(append(kept, archived...), s.listedOf(o))
	})
	return slices.DeleteFunc(tasks, func(t *Task) bool {
		if year == current {
			return pastYearOf(t, current) != ""
		}
		return ClosedYear(t) != year
	}), whole
}

// ClosedInYear: the Closed view of one year, of the tasks user sees
// (this year's view takes tasks without a usable date too), as copies.
// whole: as OpenWhole's.
func (s *Store) ClosedInYear(user asker.Asker, year string) (tasks []*Task, whole bool) {
	s.readLock()
	defer s.readUnlock()
	tasks = []*Task{}
	all, whole := s.closedOfYear(user, year)
	for _, t := range all {
		tasks = append(tasks, t.Clone())
	}
	return tasks, whole
}

// ClosedPage: the Closed view of one year as it shows it: of the closed
// tasks user sees that keep takes, the latest closed first, the first limit
// (and as many more as it takes to have the task must among them, "" for
// none), as copies; and how many there are in all. keep looks at each task
// without a copy (closedOfYear), so a year's closed tasks are looked through
// and a page of them is copied: the view of a team's year is tens of
// megabytes of tasks, and it shows fifty. whole: as
// OpenWhole's.
func (s *Store) ClosedPage(user asker.Asker, year string, keep func(*Task) bool, limit int, must taskmodel.TaskRef) (page []*Task, total int, whole bool) {
	s.readLock()
	defer s.readUnlock()
	all, whole := s.closedOfYear(user, year)
	all = slices.DeleteFunc(all, func(t *Task) bool { return !keep(t) })
	slices.SortStableFunc(all, func(a, b *Task) int {
		return cmp.Or(cmp.Compare(b.ClosedAt, a.ClosedAt), cmp.Compare(a.ID, b.ID))
	})
	if must.ID != "" {
		if i := slices.IndexFunc(all, func(t *Task) bool { return must.Names(t.ID, t.Owner) }); i >= limit {
			limit = i + 1
		}
	}
	page = []*Task{}
	for _, t := range all[:min(limit, len(all))] {
		page = append(page, t.Clone())
	}
	return page, len(all), whole
}

// Look shows fn each task of the task file at path, owner's, without a copy
// (lookAt): for who keeps something of each and not the task (the search's
// records). False when the file is not there or can't be read.
func (s *Store) Look(path string, owner Owner, fn func(*Task)) bool {
	read, _ := s.look(path, owner, fn)
	return read
}

// TaskIn: the task id of the task file at path, owner's, as a copy; nil
// when the file doesn't hold it (any more). whole: as lookAt's: false where
// it is nil because the file can't be read.
func (s *Store) TaskIn(path, id string, owner Owner) (task *Task, whole bool) {
	tasks, exists, ok := s.peekFile(path)
	whole = s.wholeRead(path, exists, ok)
	for _, t := range tasks {
		if t.ID == id {
			c := t.Clone()
			c.Owner = owner
			return c, whole
		}
	}
	return nil, whole
}

// IsArchive: path is an archive, an earlier month's closed tasks: a file
// that rarely changes.
func IsArchive(path string) bool { return archiveNameRE.MatchString(filepath.Base(path)) }

// CountClosedInYear: how many of the closed tasks of a year user sees in
// takes (the Closed link's number, asked for after every write): counted
// by looking, without a copy of a year's tasks (closedOfYear). whole: as
// OpenWhole's.
func (s *Store) CountClosedInYear(user asker.Asker, year string, in func(*Task) bool) (n int, whole bool) {
	s.readLock()
	defer s.readUnlock()
	all, whole := s.closedOfYear(user, year)
	for _, t := range all {
		if in(t) {
			n++
		}
	}
	return n, whole
}

// ReadAllStrict: the open tasks user sees and every closed one (this
// month's and the archives'), read together as a reader takes them (what
// user doesn't see left out: shows), but strictly: a file that is there and
// can't be read, or a lists folder or list's folder that can't be listed, is ErrCorrupt, so
// a copy of them (an export) never lacks a file's tasks without a word. Under the readers' lock, not the write lock
// (Lock): writes go on deciding meanwhile.
func (s *Store) ReadAllStrict(user asker.Asker) (open, closed []*Task, err error) {
	s.readLock()
	defer s.readUnlock()
	open, closed = []*Task{}, []*Task{}
	for _, o := range s.Owners(user) {
		folders, _ := s.taskFoldersOf(o)
		untold := folders.untold()
		if s.saidUnlisted(o, untold); untold != nil {
			return nil, nil, ErrCorrupt
		}
		a, err := s.readDirs(o, folders.dirs, true, oneFile(openIn))
		if err != nil {
			return nil, nil, err
		}
		c, err := s.readDirs(o, folders.dirs, true, func(dir string) ([]string, error) {
			archives, err := folders.archives(dir)
			return append(archives, closedIn(dir)), err
		})
		if err != nil {
			return nil, nil, err
		}
		for _, t := range slices.Concat(a, c) {
			t.Owner = o
		}
		a, c = oneOfTwo(a, c)
		open, closed = append(open, a...), append(closed, c...)
	}
	return open, closed, nil
}
