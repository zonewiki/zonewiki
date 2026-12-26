// Closed tasks: archiving earlier months, the closed page, counts, and
// the whole strict read.

package taskfiles

import (
	"cmp"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/storage"
)

// ArchiveOldClosed rolls earlier months' closed tasks into their
// archives (at start; every write files by month too), files a task found
// in another folder than its list's there, and writes files in another
// format (a hand-edited file) as Zonewiki writes them, so later commits show
// only what changed; the files of owners (of EveryOwner: the caller leaves
// out those nobody may write), one landing per store (StoreOf), in the
// keys' order, each a whole write of its own (archiveStore). An owner whose
// store can't be told is the error, nothing of theirs written; an
// unreadable file or lists folder is left alone (its owner's files are);
// a landing refused or taken back (nothing filed, or a task in two files
// at worst) is too, and the stores after it still land: the errors
// joined, so that a start doesn't take the files for filed. The commit
// says archived when closed tasks went into an archive, rewritten when
// files were only written again (the caller's words).
func (s *Store) ArchiveOldClosed(owners []Owner, rewritten, archived commitwords.Subject) error {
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
		failed = errors.Join(failed, s.archiveStore(byStore[key], rewritten, archived))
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
func (s *Store) archiveStore(owners []Owner, rewritten, archived commitwords.Subject) error {
	s.Lock()
	defer s.Unlock()
	moved := false
	tl, unread := s.fileOwners(owners, true, nil, func(o Owner, closed []*Task) {
		for _, t := range closed {
			if m := pastMonthOf(t, s.currentMonth()); m != "" {
				there, _ := s.Exists(archiveIn(s.dirOf(o, t.List), m)) // the message's word alone
				moved = moved || !there
			}
		}
	})
	msg := rewritten
	if moved {
		msg = archived
	}
	if len(tl.writes) == 0 {
		return unread
	}
	_, err := s.landTasks(asker.User(""), msg, tl, nil)
	if errors.Is(err, storage.ErrNotCommitted) && !errors.Is(err, storage.ErrTakeBack) {
		oplog.Logf("%s: not committed, the files stay as written: %v", msg, err)
		err = nil
	}
	return errors.Join(unread, err)
}

// FileMendedLocked files every task of owners' that is in another folder
// than its list's where it belongs, each first handed to mend (nil:
// none), which may change it, its file written with the change: what a
// start mends in the shared tasks (SetUpTasks: those of no list put in
// #general), in the landing that files them, by user with message, also
// (files that write wrote, a registry) with it: all or none. A view the
// write in progress holds is given back before the landing and taken
// again while it places (landTasks). An owner whose files can't be read
// refuses it, also committed alone (landOrAlso).
func (s *Store) FileMendedLocked(user asker.Asker, message commitwords.Subject, owners []Owner, mend func(t *Task), also ...string) error {
	tl, err := s.fileOwners(owners, false, mend, nil)
	_, err = s.landOrAlso(user, message, nil, tl, err, also)
	return err
}

// fileOwners: the files of owners, as read (readOwnerStrict), planned
// where each task belongs (with reformat in Zonewiki's format:
// writePlanned) as one landing; an owner whose files can't be read or
// planned is left out, and its error joined in err. look, where not
// nil, is shown each owner's closed tasks as read; mend (FileMendedLocked)
// is handed each task first.
func (s *Store) fileOwners(owners []Owner, reformat bool, mend func(*Task), look func(Owner, []*Task)) (*taskLanding, error) {
	all := &taskLanding{paths: map[string]string{}, last: map[string][]*Task{}, at: map[string]int{}}
	var failed error
	s.basis = nil
	s.spendRead() // it rested on that
	for _, o := range owners {
		tl, err := s.fileOwner(o, reformat, mend, look)
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		all.join(tl)
	}
	return all, failed
}

// fileOwner: owner's files, as fileOwners plans them.
func (s *Store) fileOwner(owner Owner, reformat bool, mend func(*Task), look func(Owner, []*Task)) (*taskLanding, error) {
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
	if look != nil {
		look(owner, closed)
	}
	r := &writeRead{owners: []Owner{owner}, folders: map[Owner]taskFolders{owner: folders}, every: true}
	files, err := s.planOwner(r, owner, active, closed, true, false)
	if err != nil {
		return nil, err
	}
	files, err = s.keepOldCopies(files)
	if err != nil {
		return nil, err
	}
	return s.writePlanned(files, slices.Concat(active, closed), reformat, false)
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
}

// RecentClosed: the closed tasks user sees of this month and the last (the
// current closed files and last month's archives): what a page view may
// read beside the open tasks (they are parsed once), where an older archive
// is never read for it.
//
// Those of them keep takes, as copies; keep looks at each without one
// (lookAt), so a page view copies the few it wants, not two months' tasks.
func (s *Store) RecentClosed(user asker.Asker, keep func(*Task) bool) []*Task {
	last := "closed-" + s.Now().AddDate(0, 0, 1-s.Now().Day()).AddDate(0, -1, 0).Format("2006-01") + ".json"
	s.readLock()
	defer s.readUnlock()
	out := []*Task{}
	for _, o := range s.Owners(user) {
		two, mine := s.twice(user, o), []*Task{}
		for _, d := range s.dirs(user, o) {
			files := []string{closedIn(d)}
			p := filepath.Join(d, last)
			if there, _ := s.Exists(p); there { // a reader's: none where it can't look
				files = append(files, p)
			}
			for _, p := range files {
				s.lookAt(p, o, func(t *Task) {
					if !openNewer(two, p, t) && keep(t) {
						mine = append(mine, t.Clone())
					}
				})
			}
		}
		out = append(out, unique(mine, s.listedOf(o))...)
	}
	return unique(out, func(*Task) bool { return false }) // of two owners' files the newer, else the first
}

// lookAt shows fn each task of the file at path, owner's, without copying
// what the cache keeps: a look-alike of the task whose lists and texts are
// the cache's own, so fn only reads it (and keeps none of it). Without
// the old copies an open move took to another file, as ReadLenient.
func (s *Store) lookAt(path string, owner Owner, fn func(*Task)) {
	tasks, _, ok := s.peekFile(path)
	if !ok {
		return
	}
	tasks, _ = s.withoutSuperseded(path, tasks)
	for _, t := range tasks {
		shown := *t
		shown.Owner = owner
		fn(&shown)
	}
}

// ClosedPage: the Closed view of one year as it shows it: of the closed
// tasks user sees that keep takes, the latest closed first, the first limit
// (and as many more as it takes to have the task must among them, "" for
// none), as copies; and how many there are in all. keep looks at each task
// without a copy (lookAt), so a year's closed tasks are looked through and
// a page of them is copied: the view of a team's year is tens of megabytes
// of tasks, and it shows fifty.
//
//zone:complex 18
func (s *Store) ClosedPage(user asker.Asker, year string, keep func(*Task) bool, limit int, must string) (page []*Task, total int) {
	current := s.CurrentYear()
	type found struct {
		closedAt, id, path string
		owner              Owner
	}
	var all []found
	s.readLock()
	defer s.readUnlock()
	for _, o := range s.Owners(user) {
		two := s.twice(user, o)
		for _, d := range s.dirs(user, o) {
			files := []string{closedIn(d)}
			for _, p := range s.archivesIn(d) {
				if archiveYear(p) == year {
					files = append(files, p)
				}
			}
			for _, p := range files {
				s.lookAt(p, o, func(t *Task) {
					if !openNewer(two, p, t) && (year == current && pastYearOf(t, current) == "" || year != current && ClosedYear(t) == year) && keep(t) {
						all = append(all, found{t.ClosedAt, t.ID, p, o})
					}
				})
			}
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		return cmp.Or(cmp.Compare(all[j].closedAt, all[i].closedAt), cmp.Compare(all[i].id, all[j].id)) < 0
	})
	seen := map[string]bool{}
	unique := all[:0]
	for _, f := range all {
		if !seen[f.id] {
			seen[f.id] = true
			unique = append(unique, f)
		}
	}
	all = unique
	if must != "" {
		if i := slices.IndexFunc(all, func(f found) bool { return f.id == must }); i >= limit {
			limit = i + 1
		}
	}
	page = []*Task{}
	for _, f := range all[:min(limit, len(all))] {
		if t := s.TaskIn(f.path, f.id, f.owner); t != nil {
			page = append(page, t)
		}
	}
	return page, len(all)
}

// Look shows fn each task of the task file at path, owner's, without a copy
// (lookAt): for who keeps something of each and not the task (the search's
// records). False when the file is not there or can't be read.
func (s *Store) Look(path string, owner Owner, fn func(*Task)) bool {
	_, _, ok := s.peekFile(path)
	if ok {
		s.lookAt(path, owner, fn)
	}
	return ok
}

// TaskIn: the task id of the task file at path, owner's, as a copy; nil
// when the file doesn't hold it (any more).
func (s *Store) TaskIn(path, id string, owner Owner) *Task {
	tasks, _, ok := s.peekFile(path)
	if !ok {
		return nil
	}
	tasks, _ = s.withoutSuperseded(path, tasks)
	for _, t := range tasks {
		if t.ID == id {
			c := t.Clone()
			c.Owner = owner
			return c
		}
	}
	return nil
}

// IsArchive: path is an archive, an earlier month's closed tasks: a file
// that rarely changes.
func IsArchive(path string) bool { return archiveNameRE.MatchString(filepath.Base(path)) }

// CountClosedInYear: how many of the closed tasks of a year user sees in
// takes (the Closed link's number, asked for after every write): counted
// by looking, without a copy of a year's tasks.
func (s *Store) CountClosedInYear(user asker.Asker, year string, in func(*Task) bool) int {
	current := s.CurrentYear()
	s.readLock()
	defer s.readUnlock()
	n := 0
	for _, o := range s.Owners(user) {
		two := s.twice(user, o)
		count := func(t *Task) {
			if (year == current && pastYearOf(t, current) == "" || year != current && ClosedYear(t) == year) && in(t) {
				n++
			}
		}
		for _, d := range s.dirs(user, o) {
			s.lookAt(closedIn(d), o, func(t *Task) {
				if !openNewer(two, closedIn(d), t) {
					count(t)
				}
			})
			for _, p := range s.archivesIn(d) {
				if archiveYear(p) == year {
					s.lookAt(p, o, count)
				}
			}
		}
	}
	return n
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
