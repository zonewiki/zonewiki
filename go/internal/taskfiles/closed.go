// Closed tasks: archiving earlier months, the closed page, counts, and
// the whole strict read.

package taskfiles

import (
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"zonewiki/internal/asker"
	"zonewiki/internal/oplog"
	"zonewiki/internal/storage"
)

// ArchiveOldClosed rolls earlier months' closed tasks into their
// archives (at start; every write files by month too), files a task found
// in another folder than its list's there, and writes files in another
// format (a hand-edited file) as Zonewiki writes them, so later commits show
// only what changed; the files of owners (of EveryOwner: the caller leaves
// out those nobody may write), in one commit. An unreadable
// file or lists folder is left alone (its owner's files are), and is the
// error, so that a start doesn't take the files for filed. The commit says archived when closed tasks went into an archive,
// rewritten when files were only written again (the caller's words).
// A commit that fails is logged; the files stay as written.
func (s *Store) ArchiveOldClosed(owners []Owner, rewritten, archived string) error {
	s.Lock()
	defer s.Unlock()
	moved := false
	var changed []string
	var unread error
	for _, o := range owners {
		active, closed, err := s.readOwnerStrict(Everyone, o)
		if err != nil {
			unread = errors.Join(unread, err)
			continue
		}
		for _, t := range closed {
			if m := pastMonthOf(t, s.currentMonth()); m != "" {
				there, _ := s.exists(archiveIn(s.dirOf(o, t.List), m)) // the message's word alone
				moved = moved || !there
			}
		}
		changed = append(changed, s.fileOwner(o, active, closed, true)...)
	}
	if len(changed) == 0 {
		return unread
	}
	msg := rewritten
	if moved {
		msg = archived
	}
	s.Release() // every file is written: readers don't wait for git
	if _, err := s.landTasks(asker.User(""), msg, &taskLanding{}, changed); err != nil {
		oplog.Logf("%s: not committed, the files stay as written: %v", msg, err)
	}
	return unread
}

// FileByListLocked files every task of owners' that is in another folder
// than its list's where it belongs (after a write that put tasks back into
// the files they were read from with another list: a list renamed, the
// shared tasks a start put in #general), and
// returns the paths written and removed, for that write's commit.
func (s *Store) FileByListLocked(owners []Owner) []string {
	s.Hold()
	var changed []string
	for _, o := range owners {
		active, closed, err := s.readOwnerStrict(Everyone, o)
		if err != nil {
			continue
		}
		changed = append(changed, s.fileOwner(o, active, closed, false)...)
	}
	return changed
}

// fileOwner: owner's tasks, as read (readOwnerStrict), written where each
// belongs (with reformat in Zonewiki's format: writePlanned); the paths
// written and removed. A file that fails is left as it is, and the files
// that would lose a task to it: this is never worth failing over.
func (s *Store) fileOwner(owner Owner, active, closed []*Task, reformat bool) []string {
	more, err := s.planClosed(Everyone, owner, closed)
	if err != nil {
		return nil
	}
	s.basis = nil
	tl, err := s.writePlanned(append(s.planOpen(Everyone, owner, active, false), more...), slices.Concat(active, closed), reformat, false)
	if err != nil {
		return nil
	}
	return s.writeOnDisk(tl)
}

// writeOnDisk: tl's writes made on the disk, in their order, as a start's
// filing and a list's rename write theirs until they land through the
// store (the storage plan's B6.3b2b): each text atomically (writeFile:
// durably where Durable), each removal with its folder where nothing
// else is in it; the first that fails stops them (a task in two files
// at worst: writePlanned's order). The paths written and removed.
func (s *Store) writeOnDisk(tl *taskLanding) []string {
	s.Hold()
	var changed []string
	for _, w := range tl.writes {
		path := tl.paths[w.Rel]
		if w.Text == nil {
			if os.Remove(path) == nil {
				s.forget(path)
				s.rebased(w.Rel, storage.Stamp{})
				changed = appendNew(changed, path)
			}
			_ = os.Remove(filepath.Dir(path)) // a list's folder, when nothing else is in it
			continue
		}
		if s.writeFile(path, tl.last[w.Rel], *w.Text, w.Durable) != nil {
			break
		}
		changed = appendNew(changed, path)
	}
	return changed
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
	s.view.RLock()
	defer s.view.RUnlock()
	out := []*Task{}
	for _, o := range s.Owners(user) {
		two := s.twice(user, o)
		for _, d := range s.dirs(user, o) {
			files := []string{closedIn(d)}
			p := filepath.Join(d, last)
			if there, _ := s.exists(p); there { // a reader's: none where it can't look
				files = append(files, p)
			}
			for _, p := range files {
				s.lookAt(p, o, func(t *Task) {
					if !openNewer(two, p, t) && keep(t) {
						c := t.Clone()
						out = append(out, c)
					}
				})
			}
		}
	}
	return unique(out)
}

// lookAt shows fn each task of the file at path, owner's, without copying
// what the cache keeps: a look-alike of the task whose lists and texts are
// the cache's own, so fn only reads it (and keeps none of it).
func (s *Store) lookAt(path string, owner Owner, fn func(*Task)) {
	tasks, _, ok := s.peekFile(path)
	if !ok {
		return
	}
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
func (s *Store) ClosedPage(user asker.Asker, year string, keep func(*Task) bool, limit int, must string) (page []*Task, total int) {
	current := s.CurrentYear()
	type found struct {
		closedAt, id, path string
		owner              Owner
	}
	var all []found
	s.view.RLock()
	defer s.view.RUnlock()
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
	s.view.RLock()
	defer s.view.RUnlock()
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
	s.view.RLock()
	defer s.view.RUnlock()
	open, closed = []*Task{}, []*Task{}
	for _, o := range s.Owners(user) {
		folders, err := s.taskFoldersOf(o)
		if err != nil {
			oplog.Logf("task files: %v", err)
			return nil, nil, ErrCorrupt
		}
		a, err := s.readDirs(folders.dirs, true, oneFile(openIn))
		if err != nil {
			return nil, nil, err
		}
		c, err := s.readDirs(folders.dirs, true, func(dir string) ([]string, error) {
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
