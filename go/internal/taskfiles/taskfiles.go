// Package taskfiles is the tasks on disk: the files of a wiki's task lists,
// read and written under one lock.
//
// The shared tasks are in _tasks/ (tasks.json: the open ones;
// closed.json: this month's closed; closed-YYYY-MM.json: an earlier
// month's), a user's private ones in the same files under
// spaces/~/<user>/_tasks/: private because they lie in their folder, like
// their pages. A task's file says whose it is (Task.Owner: the shared
// owner, a user's, a group's), and a write files it there.
//
// Each list has its files in a folder of its own, lists/<name>/ in its
// owner's _tasks/ (the same three kinds of file); the tasks in no list (an
// Inbox's) are in _tasks/ itself. So a write costs what its list weighs,
// not what the wiki weighs: a file is written whole and kept whole in git
// at every change. Which list a task is in is the task's to say (its
// `list`), as ever: the folder is where a write files it (dirOf), a read
// takes every folder, and a task found in another list's folder (a file
// moved by hand, a list renamed) is filed where it belongs by the next
// write of its owner's tasks, or at start (ArchiveOldClosed).
//
// A Store knows nothing of Zonewiki's process: the wiki's folder, its users,
// the clock, who may write and how a write is committed are handed to it.
package taskfiles

import (
	"cmp"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"zonewiki/internal/asker"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/oplog"
	"zonewiki/internal/taskmodel"
)

type Task = taskmodel.Task

// Owner: whose tasks and lists are (package taskmodel's), which says
// which folder holds their files (Dir).
type Owner = taskmodel.Owner

// DirName is the tasks' folder, in the wiki and in a user's private folder.
const DirName = "_tasks"

// ErrCorrupt: a task list file is there but unreadable; a write refuses
// rather than overwriting it with a partial list.
var ErrCorrupt = errors.New("task storage temporarily unavailable, please retry")

// Store is a wiki's task files. Its fields are set once, before use.
type Store struct {
	// Root: the wiki's folder.
	Root func() string
	// Folder: the folder owner's task files are kept in (slash-separated,
	// relative to Root; Dir is its DirName): "" for the shared ones
	// (taskmodel.SharedOwner), a user's own folder, a group's
	// (taskmodel.SpaceOwner).
	// Where a task is kept is who sees it, as for a page, so where that is
	// is the wiki's to say, not the store's.
	Folder func(owner Owner) string
	// FolderOwner: whose files a folder (slash-separated, as
	// Folder gives them) holds, Folder read back; false for any other.
	FolderOwner func(folder string) (owner Owner, ok bool)
	// Users: the users who may have task files of their own, sorted.
	Users func() []string
	// Private: user has task files of their own (a user).
	Private func(user asker.Asker) bool
	// NoTasks: user sees no task at all (a public wiki's visitor); nil: no
	// such user. Every read asks (Owners), so nothing above it can forget to.
	NoTasks func(user asker.Asker) bool
	// MayWrite: nil when user may write the task files of each of owners
	// (none: any task file at all), else why not (a viewer; one who only
	// reads in an owner's space). Every write asks, so nothing above it can
	// forget to: of the owners whose files it changes once it has planned
	// them, before it writes any (mayWritePlanned). nil: nobody writes.
	MayWrite func(user asker.Asker, owners ...Owner) error
	// Shared: user reads and writes the shared lists and tasks (they are
	// in the main space); nil: everyone does. Never asked for
	// Everyone, which reads every owner's.
	Shared func(user asker.Asker) bool
	// Groups: the groups whose lists and tasks user reads and writes (they
	// are in them: the group's place is theirs); for Everyone every group.
	// nil: no groups. Every read and write of a user's asks, through Owners.
	Groups func(user asker.Asker) []string
	// Spaces: the private spaces of user's whose lists and tasks they read
	// and write (taskmodel.PrivateSpaceOwner); nil: none. Never asked for
	// Everyone, whose are EverySpace's.
	Spaces func(user asker.Asker) []string
	// EverySpace: every private space of the user name's, for EveryOwner;
	// nil: none.
	EverySpace func(name string) []string
	// Commit commits the files a write changed, by user ("": Zonewiki itself);
	// tasks: the ids of the tasks the write changed (Touched), for the
	// commit to name. sha: the commit it made, as git named it then ("" for
	// none).
	Commit func(user, message string, tasks []string, paths ...string) (sha string, err error)
	// CatchUp commits on its own what of the files paths an earlier write
	// left uncommitted (its commit failed), before a write that changes
	// them writes them, as well as it can: the write goes on either way.
	// nil: none.
	CatchUp func(paths []string)
	// Carry: what goes along with the tasks the write in progress filed
	// under another owner, or first filed at all (Moved), before its commit:
	// a task's files, kept in its owner's folder too. The paths it changed,
	// for the write's commit; nil: nothing goes along.
	Carry func(moved []Moved) []string
	// Now: the clock (which year closed tasks belong to the archives).
	Now func() time.Time
	// Synced: a written file's bytes go to disk before its rename
	// (atomicfile.WriteSynced; ZONE_SYNC); nil: not.
	Synced func() bool

	// mu: one write at a time, from its read to its commit (Lock).
	mu sync.Mutex
	// view: what readers see. A reader holds it shared for as long as it
	// reads (Open, All, Snapshot …); a write holds it alone from its first
	// file to its last (hold, release), so no reader sees a task between two
	// files, and lets it go before it commits: a reader waits for the files
	// of a write, never for git.
	view sync.RWMutex
	// locked: mu is held (a write is in progress); held: it holds view.
	locked, held bool
	// scope: the closed files the write in progress read
	// (ReadTasksForWriteLocked), which are the only ones it may write whole;
	// nil: it read every one (ReadForWriteLocked). Lives as long as the lock
	// is held.
	scope map[string]bool
	// touched: the tasks the write in progress changed (note, Touched).
	// Lives as long as the lock is held, or until the write's commit.
	touched touchedTasks
	// stops: nil, or what a test of this package makes of a write's task
	// file at path before it is written (writeFile): an error fails it.
	stops func(path string) error
}

// touchedTasks: of each task a write's files held or hold, by id, what the
// first file that held it had (was) and what the file that holds it has now
// (now), whose those files are (wasOf, nowOf: FileOwner), and the ids in the
// order they came.
type touchedTasks struct {
	was, now     map[string]*Task
	wasOf, nowOf map[string]Owner
	order        []string
}

// Moved: a task the write in progress filed under another owner than the
// file that held it before (From, To), or filed where no file held it
// before (New: a task made, restored or imported; From is then nobody's).
type Moved struct {
	ID       string
	From, To Owner
	New      bool
}

// Lock serializes every read-modify-write of the task files: two concurrent
// task changes would otherwise lose each other's writes. A write holds it
// from its read to its commit; the methods named …Locked expect it held
// (Go's mutex isn't reentrant), the others take it themselves or only read.
// Readers don't take it: they wait only while a write replaces its files
// (view), not while it reads, decides or commits. So a section under Lock
// calls none of the reading methods that aren't named …Locked.
func (s *Store) Lock() { s.mu.Lock(); s.locked = true }
func (s *Store) Unlock() {
	s.Release()
	s.scope, s.locked, s.touched = nil, false, touchedTasks{}
	s.mu.Unlock()
}

// note: the write in progress wrote tasks into the file at path, or
// removed it (tasks nil), where it held old before (peekFile's, taken
// before the write: no copy, nothing of it changed): what the file held
// and what it holds now are kept for Touched and moved. Only once the file
// is written, so a task whose new file failed is not taken for moved
// (its files are carried only where it is).
func (s *Store) note(path string, old, tasks []*Task) {
	t := &s.touched
	if t.was == nil {
		t.was, t.now = map[string]*Task{}, map[string]*Task{}
		t.wasOf, t.nowOf = map[string]Owner{}, map[string]Owner{}
	}
	owner, _ := s.FileOwner(s.relOf(path))
	add := func(id string) {
		if _, ok := t.was[id]; !ok {
			if _, ok := t.now[id]; !ok {
				t.order = append(t.order, id)
			}
		}
	}
	for _, x := range old {
		add(x.ID)
		if _, ok := t.was[x.ID]; !ok {
			t.was[x.ID], t.wasOf[x.ID] = x, owner
		}
	}
	for _, x := range tasks {
		add(x.ID)
		t.now[x.ID], t.nowOf[x.ID] = x, owner
	}
}

// relOf: path (in Root) as FileOwner takes it, slash-separated and
// relative to Root.
func (s *Store) relOf(path string) string {
	rel, err := filepath.Rel(s.Root(), path)
	if err != nil {
		return ""
	}
	return filepath.ToSlash(rel)
}

// moved: the tasks the write in progress filed under another owner, or
// first filed at all, in the order it came to them (Moved); it forgets
// nothing (Touched does).
func (s *Store) moved() []Moved {
	t := s.touched
	var out []Moved
	for _, id := range t.order {
		to, nok := t.nowOf[id]
		from, wok := t.wasOf[id]
		switch {
		case !nok:
		case !wok:
			out = append(out, Moved{ID: id, To: to, New: true})
		case from != to:
			out = append(out, Moved{ID: id, From: from, To: to})
		}
	}
	return out
}

// Touched: the ids of the tasks the write in progress changed so far, in
// the order it came to them, and forgets them (for its commit): a task it
// made, deleted or changed (Same), wherever it is kept now; not one that
// only moved between files (a month's archive) or whose file was written
// for another's sake.
func (s *Store) Touched() []string {
	t := s.touched
	s.touched = touchedTasks{}
	var out []string
	for _, id := range t.order {
		was, wok := t.was[id]
		now, nok := t.now[id]
		if !wok || !nok || !now.Same(was) {
			out = append(out, id)
		}
	}
	return out
}

// Hold: the write in progress (under Lock) is about to change task files or
// registries: readers wait from here until Release, so that they see every
// file of the write or none. Every write of the store's takes it itself;
// code that writes a task file on its own (taskfiles.Write) calls it first,
// or writes it with WriteHeld, which does both.
// Without Lock (a command without a running Zonewiki, a test) there is no write
// in progress to hold it for.
func (s *Store) Hold() {
	if s.locked && !s.held {
		s.view.Lock()
		s.held = true
	}
}

// Release: the files of the write in progress (under Lock) are written:
// readers go on. Before a commit, which no reader has to wait for; Unlock
// does it at the latest.
func (s *Store) Release() {
	if s.held {
		s.held = false
		s.view.Unlock()
	}
}

// ---- where the files are ----

// Dir: the folder of owner's task files: _tasks/ in owner's Folder (the
// wiki itself for the shared tasks, taskmodel.SharedOwner), such as
// spaces/~/<user>/_tasks/ for a user's private ones (taskmodel.UserOwner)
// and spaces/<group>/_tasks/ for a group's (taskmodel.SpaceOwner).
// Where a task is kept is who sees it, as for a page: the place's folder.
func (s *Store) Dir(owner Owner) string {
	return filepath.Join(s.Root(), s.Folder(owner), DirName)
}

// FileOwner: whose task file rel is (slash-separated, relative to Root, as
// git names it): a file of open or closed tasks (tasks.json, closed.json,
// closed-YYYY-MM.json) in an owner's _tasks/ folder or in
// a list's folder there: the shared owner, a user's, a group's (Dir's
// places). False for any other file: a registry (lists.json), a task's
// files, a page.
func (s *Store) FileOwner(rel string) (owner Owner, ok bool) {
	parts := strings.Split(rel, "/")
	name, dir := parts[len(parts)-1], parts[:len(parts)-1]
	if name != "tasks.json" && name != "closed.json" && !archiveNameRE.MatchString(name) {
		return taskmodel.SharedOwner, false
	}
	if n := len(dir); n >= 3 && dir[n-2] == ListsDirName && dir[n-3] == DirName && listDirRE.MatchString(dir[n-1]) {
		dir = dir[:n-2]
	}
	switch {
	case len(dir) == 1 && dir[0] == DirName:
		return taskmodel.SharedOwner, true
	case len(dir) > 1 && dir[len(dir)-1] == DirName:
		return s.FolderOwner(strings.Join(dir[:len(dir)-1], "/"))
	}
	return taskmodel.SharedOwner, false
}

// ListsDirName: the folder of the lists' folders, in an owner's Dir.
const ListsDirName = "lists"

// listDirRE: a list's name that is its folder's name as it is: lowercase
// words as CleanList leaves them. Any other name (a dot first, a path
// separator: none a list has, but a file edited by hand may) has no folder,
// and its tasks are kept with the Inbox's.
var listDirRE = regexp.MustCompile(`^[^./\\\x00][^/\\\x00]{0,99}$`)

// dirOf: the folder of the files a task of owner's in list is kept in:
// the list's own, or owner's Dir for the tasks in no list.
func (s *Store) dirOf(owner Owner, list string) string {
	if list == "" || !listDirRE.MatchString(list) {
		return s.Dir(owner)
	}
	return filepath.Join(s.Dir(owner), ListsDirName, list)
}

// Everyone: who reads every folder (dirs): Zonewiki itself, for what is done
// over all the tasks (a start's filing, a rename's links, the search index,
// which filters by user later). No user's name: a name has no NUL.
var Everyone = asker.Asker{Name: "\x00everyone"}

// dirs: the folders that hold task files of owner's: their Dir, then each
// list's that is there, A–Z. **Who sees a task is decided by where it is
// kept**: whose files a user reads and writes is Owners, so a write never
// touches the files of a place its user doesn't see. A lists folder that
// can't be listed shows the tasks of the others; what reads strictly
// (readOwnerStrict: a write, a start's filing) is refused by listedDirs.
func (s *Store) dirs(who asker.Asker, owner Owner) []string {
	out, _ := s.listedDirs(owner)
	return out
}

// listedDirs: dirs, and the error of a lists folder that is there and
// can't be listed (none where there is no such folder): its lists' tasks
// are not among them.
func (s *Store) listedDirs(owner Owner) ([]string, error) {
	out := []string{s.Dir(owner)}
	entries, err := os.ReadDir(filepath.Join(s.Dir(owner), ListsDirName))
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	for _, e := range entries {
		dir := filepath.Join(s.Dir(owner), ListsDirName, e.Name())
		if e.IsDir() {
			out = append(out, dir)
		}
	}
	return out, err
}

// The files of one folder: its open tasks, this month's closed ones (and
// those without a usable date), and an archive of a month ("2026-03":
// closed-2026-03.json).
func openIn(dir string) string            { return filepath.Join(dir, "tasks.json") }
func closedIn(dir string) string          { return filepath.Join(dir, "closed.json") }
func archiveIn(dir, period string) string { return filepath.Join(dir, "closed-"+period+".json") }

// OpenPath: the open tasks of owner's that are in no list (the Inbox's).
func (s *Store) OpenPath(owner Owner) string { return openIn(s.Dir(owner)) }

// ClosedPath, ArchivePath: the same of their closed ones: this month's, and
// a month's archive. PathIn: one of those files' names in the folder of
// owner's list.
func (s *Store) ClosedPath(owner Owner) string { return closedIn(s.Dir(owner)) }
func (s *Store) ArchivePath(owner Owner, period string) string {
	return archiveIn(s.Dir(owner), period)
}
func (s *Store) PathIn(owner Owner, list, file string) string {
	return filepath.Join(s.dirOf(owner, list), file)
}

// Archives: every archive of owner's, of every folder.
func (s *Store) Archives(owner Owner) []string { return s.archives(Everyone, owner) }

// An archive's name: closed-YYYY-MM.json, a month's. The year is the
// first group.
var archiveNameRE = regexp.MustCompile(`^closed-(\d{4})-\d{2}\.json$`)

// archiveYear: the year an archive file is of.
func archiveYear(path string) string { return archiveNameRE.FindStringSubmatch(filepath.Base(path))[1] }

// archivesIn: a folder's archives (closed-2026-03.json …), sorted; none
// where it can't be listed (archivesListed: the error).
func archivesIn(dir string) []string {
	out, _ := archivesListed(dir)
	return out
}

// archivesListed: archivesIn, and the error of a folder that is there and
// can't be listed (none where there is no such folder): its archives are
// not among them.
func archivesListed(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() && archiveNameRE.MatchString(e.Name()) {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(out)
	return out, err
}

// archives: every archive of owner's, of every folder.
func (s *Store) archives(who asker.Asker, owner Owner) []string {
	var out []string
	for _, d := range s.dirs(who, owner) {
		out = append(out, archivesIn(d)...)
	}
	return out
}

// File: a task file and whose it is.
type File struct {
	Path  string
	Owner Owner
}

// Files: every task file of owners, of every folder: open, closed,
// archives. Where a lists folder or a list's folder can't be listed, the
// files of the folders that can and the error, which names the folder
// (for the log; the caller says ErrCorrupt): what goes over all of them (a
// rename, the filing in #general) stops, and doesn't go on over the tasks
// it can find.
func (s *Store) Files(owners []Owner) ([]File, error) {
	var out []File
	var unlisted error
	for _, o := range owners {
		dirs, err := s.listedDirs(o)
		unlisted = cmp.Or(unlisted, err)
		for _, d := range dirs {
			archives, err := archivesListed(d)
			unlisted = cmp.Or(unlisted, err)
			for _, p := range append([]string{openIn(d), closedIn(d)}, archives...) {
				out = append(out, File{p, o})
			}
		}
	}
	return out, unlisted
}

// unique: tasks with one of those that have the same id, the newer
// (newer), where the first of them was. One task in two files is a write
// that stopped between them (a task moves to another list's folder: its
// new file is written first, so nothing is lost); the next write of these
// tasks drops the other.
func unique(tasks []*Task) []*Task {
	at := make(map[string]int, len(tasks))
	out := tasks[:0]
	for _, t := range tasks {
		if i, ok := at[t.ID]; ok && t.ID != "" {
			if newer(t, out[i]) {
				out[i] = t
			}
			continue
		}
		at[t.ID] = len(out)
		out = append(out, t)
	}
	return out
}

// newer: a is a later state of its task than b, the same task found in two
// files (a write that stopped between them, the file that gains a task
// written before the one that loses it): by the time of the last change
// its history has, then by how many changes it has, then the closed one.
func newer(a, b *Task) bool {
	la, lb := lastChange(a), lastChange(b)
	if la != lb {
		return la > lb
	}
	if len(a.History) != len(b.History) {
		return len(a.History) > len(b.History)
	}
	return !a.IsOpen() && b.IsOpen()
}

func lastChange(t *Task) string {
	if len(t.History) == 0 {
		return ""
	}
	return t.History[len(t.History)-1].At
}

// oneOfTwo: an owner's open tasks and closed ones (Task.Owner says whose)
// without the copy of a task that both have, the older (newer): a write
// that stopped between a task's open file and its closed one. So a reader
// sees it once, and the write that follows a read leaves it in one file.
func oneOfTwo(active, closed []*Task) ([]*Task, []*Task) {
	if len(active) == 0 || len(closed) == 0 {
		return active, closed
	}
	key := func(t *Task) string { return t.ID + "\x00" + t.Owner.String() }
	shut := make(map[string]*Task, len(closed))
	for _, t := range closed {
		shut[key(t)] = t
	}
	var older map[*Task]bool
	for _, t := range active {
		if c := shut[key(t)]; c != nil {
			if older == nil {
				older = map[*Task]bool{}
			}
			if newer(c, t) {
				older[t] = true
			} else {
				older[c] = true
			}
		}
	}
	if older == nil {
		return active, closed
	}
	drop := func(t *Task) bool { return older[t] }
	return slices.DeleteFunc(active, drop), slices.DeleteFunc(closed, drop)
}

// twice: of owner's tasks, those in one of their open files and one of
// their current closed files (closed.json) at once (oneOfTwo), by id:
// true where the closed copy is the newer. nil for none, the usual: the
// closed ones are looked through, not copied.
func (s *Store) twice(who asker.Asker, owner Owner) map[string]bool {
	var shut map[string]*Task
	dirs := s.dirs(who, owner)
	for _, d := range dirs {
		kept, _, _ := peekFile(closedIn(d))
		for _, t := range kept {
			if shut == nil {
				shut = map[string]*Task{}
			}
			shut[t.ID] = t
		}
	}
	if shut == nil {
		return nil
	}
	var out map[string]bool
	for _, d := range dirs {
		kept, _, _ := peekFile(openIn(d))
		for _, t := range kept {
			if c := shut[t.ID]; c != nil {
				if out == nil {
					out = map[string]bool{}
				}
				out[t.ID] = newer(c, t)
			}
		}
	}
	return out
}

// openOf, closedOf, archivedOf: owner's open tasks, their closed ones of
// the current files, and their archived ones, of every folder. strict: for
// a write, where a file that is there but unreadable is ErrCorrupt.
func (s *Store) openOf(who asker.Asker, owner Owner, strict bool) ([]*Task, error) {
	tasks, err := s.readEach(who, owner, strict, oneFile(openIn))
	// In the order they were made, as one file kept them (a new task is
	// its file's last): what shows tasks newest first goes by this order
	// where two were made in the same second.
	slices.SortStableFunc(tasks, func(a, b *Task) int { return cmp.Compare(a.CreatedAt, b.CreatedAt) })
	return tasks, err
}
func (s *Store) closedOf(who asker.Asker, owner Owner, strict bool) ([]*Task, error) {
	return s.readEach(who, owner, strict, oneFile(closedIn))
}
func (s *Store) archivedOf(who asker.Asker, owner Owner, strict bool) ([]*Task, error) {
	return s.readEach(who, owner, strict, archivesListed)
}
func (s *Store) readEach(who asker.Asker, owner Owner, strict bool, files func(dir string) ([]string, error)) ([]*Task, error) {
	return s.readFiles(who, owner, strict, files)
}

// oneFile: the file named of each folder, for readFiles.
func oneFile(name func(dir string) string) func(dir string) ([]string, error) {
	return func(dir string) ([]string, error) { return []string{name(dir)}, nil }
}

// readFiles: the tasks of owner's files that files names in each folder
// (dirs), each once; strict: a file that is there but unreadable, or a
// folder files can't list, is ErrCorrupt (the folder logged). Every task in
// a folder of owner's is seen by who sees owner's place: who sees a task is
// where it is kept.
func (s *Store) readFiles(who asker.Asker, owner Owner, strict bool, files func(dir string) ([]string, error)) ([]*Task, error) {
	return readDirs(s.dirs(who, owner), strict, files)
}

// readDirs: readFiles of the folders dirs.
func readDirs(dirs []string, strict bool, files func(dir string) ([]string, error)) ([]*Task, error) {
	tasks := []*Task{}
	for _, d := range dirs {
		paths, err := files(d)
		if err != nil && strict {
			oplog.Logf("task files: %v", err)
			return nil, ErrCorrupt
		}
		for _, p := range paths {
			var l []*Task
			if strict {
				var err error
				if l, err = ReadStrict(p); err != nil {
					return nil, err
				}
			} else {
				l = ReadLenient(p)
			}
			tasks = append(tasks, l...)
		}
	}
	return unique(tasks), nil
}

// ---- whose files ----

// Owners: whose task files user reads and writes: the shared ones where
// they read them (Shared) and their own and those of the groups they are
// in.
func (s *Store) Owners(user asker.Asker) []Owner {
	if s.NoTasks != nil && s.NoTasks(user) {
		return nil
	}
	var out []Owner
	if s.Shared == nil || user.Name == Everyone.Name || s.Shared(user) {
		out = append(out, taskmodel.SharedOwner)
	}
	if s.Private(user) {
		out = append(out, taskmodel.UserOwner(user.Name))
	}
	if s.Spaces != nil && user.Name != Everyone.Name {
		out = append(out, spaceOwners(user.Name, s.Spaces(user))...)
	}
	return append(out, s.groupOwners(user)...)
}

// spaceOwners: the owners of the user name's private spaces spaces.
func spaceOwners(name string, spaces []string) []Owner {
	var out []Owner
	for _, sp := range spaces {
		out = append(out, taskmodel.PrivateSpaceOwner(name, sp))
	}
	return out
}

// groupOwners: the owners of the groups user reads and writes.
func (s *Store) groupOwners(user asker.Asker) []Owner {
	if s.Groups == nil {
		return nil
	}
	var out []Owner
	for _, g := range s.Groups(user) {
		out = append(out, taskmodel.SpaceOwner(g))
	}
	return out
}

// EveryOwner: the owners of every task list, for what is done over all of
// them (the yearly archive, a rename's links, the search index).
func (s *Store) EveryOwner() []Owner {
	out := []Owner{taskmodel.SharedOwner}
	for _, u := range s.Users() {
		out = append(out, taskmodel.UserOwner(u))
		if s.EverySpace != nil {
			out = append(out, spaceOwners(u, s.EverySpace(u))...)
		}
	}
	return append(out, s.groupOwners(Everyone)...)
}

// eachOwner: the tasks list gives for each of owners, marked as theirs
// (Task.Owner), in that order.
func eachOwner(owners []Owner, list func(owner Owner) []*Task) []*Task {
	out := []*Task{}
	for _, o := range owners {
		for _, t := range list(o) {
			t.Owner = o
			out = append(out, t)
		}
	}
	return out
}

// ---- reading and writing a file ----

// What a file held when it was last parsed: every page view reads the open
// tasks (the Tasks links' count), and a write reads every file, so a file
// is parsed once and handed out as copies until it changes. Zonewiki is one
// process and writes its task files here (Write, which forgets the file); a
// file changed by hand is a file with another time, size or inode.
type parsedFile struct {
	info  os.FileInfo
	tasks []*Task
	ok    bool      // it held a list of tasks
	used  time.Time // when it was last read
}

// archiveKept: how long an archive (an earlier month's closed tasks) stays
// parsed after it was last read. The open tasks and this month's closed
// ones are read all the time; an archive is read by the Closed view of its
// year, a search's index and a change to an old task, and a wiki keeps
// years of them: parsed and kept, they are most of what Zonewiki holds in
// memory (62 of 163 MB with 80,000 tasks, measured 2026-11-15).
const archiveKept = 10 * time.Minute

// parses counts the task files parsed (Parsed): what a test and the bench
// ask to see that something didn't read the wiki's task files.
var parses atomic.Int64

// Parsed: how many task files were parsed since Zonewiki started.
func Parsed() int64 { return parses.Load() }

// ForgetParsed: nothing is kept parsed, as when Zonewiki starts.
func ForgetParsed() {
	parsed.Lock()
	clear(parsed.files)
	parsed.Unlock()
}

// KeepsParsed: the task file at path is kept parsed (it was read, and not
// forgotten since).
func KeepsParsed(path string) bool {
	parsed.Lock()
	defer parsed.Unlock()
	_, ok := parsed.files[path]
	return ok
}

// forgetOldArchives drops the archives nobody read for archiveKept (with
// parsed locked; when a file is parsed, which is when the cache grows).
func forgetOldArchives(now time.Time) {
	for path, f := range parsed.files {
		if archiveNameRE.MatchString(filepath.Base(path)) && now.Sub(f.used) > archiveKept {
			delete(parsed.files, path)
		}
	}
}

var parsed = struct {
	sync.Mutex
	files map[string]parsedFile
}{files: map[string]parsedFile{}}

// readFile: path's tasks as copies of their own (a caller may change them);
// exists: there is such a file to read; ok: it holds a list of tasks.
func readFile(path string) (tasks []*Task, exists, ok bool) {
	kept, exists, ok := peekFile(path)
	if !ok {
		return nil, exists, false
	}
	out := make([]*Task, len(kept))
	for i, t := range kept {
		out[i] = t.Clone()
	}
	return out, true, true
}

// peekFile: path's tasks as the cache keeps them, for a reader that only
// looks: no copies, so nothing of them may be changed, and whose they are
// is not in them (Owner is ""). A write replaces a file's tasks, it never
// changes them, so they stay what they were for whoever still holds them.
func peekFile(path string) (tasks []*Task, exists, ok bool) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, !errors.Is(err, os.ErrNotExist), false
	}
	now := time.Now()
	parsed.Lock()
	defer parsed.Unlock()
	f, hit := parsed.files[path]
	if !hit || !os.SameFile(f.info, info) || !f.info.ModTime().Equal(info.ModTime()) || f.info.Size() != info.Size() {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, true, false
		}
		// The file as it was read: a write between the stat and the read
		// shows as a change next time.
		f = parsedFile{info: info}
		if strings.TrimSpace(string(raw)) != "" {
			f.tasks, f.ok = taskmodel.Parse(raw)
		}
		parses.Add(1)
		forgetOldArchives(now)
	}
	f.used = now
	parsed.files[path] = f
	return f.tasks, true, f.ok
}

// ReadStrict reads a task list for a write: a file that is there but
// unusable (empty, not JSON, not a list) is ErrCorrupt, never [].
func ReadStrict(path string) ([]*Task, error) {
	tasks, exists, ok := readFile(path)
	switch {
	case !exists:
		return []*Task{}, nil
	case !ok:
		return nil, ErrCorrupt
	}
	return tasks, nil
}

// ReadLenient reads a task list for reading: missing or unreadable is [].
func ReadLenient(path string) []*Task {
	tasks, _, ok := readFile(path)
	if !ok {
		return []*Task{}
	}
	return tasks
}

// WriteHeld: Write, for code that writes a task file on its own under
// Lock, the write in progress held first (Hold).
func (s *Store) WriteHeld(path string, tasks []*Task) error {
	s.Hold()
	return Write(path, tasks, s.synced())
}

// synced: the store's writes sync a file's bytes (Synced).
func (s *Store) synced() bool { return s.Synced != nil && s.Synced() }

// Write writes a task list file, atomically, its bytes on disk before its
// rename when synced (ZONE_SYNC).
func Write(path string, tasks []*Task, synced bool) error {
	text, err := taskmodel.Encode(tasks)
	if err != nil {
		return err
	}
	return writeTasks(path, tasks, text, false, synced)
}

// writeTasks writes a task file, atomically: tasks as text (their
// taskmodel.Encode). Every write of one passes here: the change is counted,
// and the file is known as parsed from then on (copies of tasks), so the
// next read doesn't parse what was just written. It is written durably
// (atomicfile.WriteDurable) where durable (a write between owners:
// writePlanned, whose files are on disk in the order it writes them) or,
// where not synced, where it is new: a new file that a crash of the host
// left empty is refused by every write after (peekFile), a rewrite left
// so is on most disks flushed with its rename, and is cheap to lose. Where
// synced (ZONE_SYNC) its bytes are synced before the rename
// (WriteSynced), a new one's too, so it is never left empty; its folder
// is then synced by the write's Land (atomicfile.SyncDirs), not twice.
func writeTasks(path string, tasks []*Task, text string, durable, synced bool) error {
	parsed.Lock()
	defer parsed.Unlock()
	delete(parsed.files, path)
	changed(path)
	write := atomicfile.Write
	if synced {
		write = atomicfile.WriteSynced
	}
	if _, err := os.Stat(path); durable || !synced && errors.Is(err, os.ErrNotExist) {
		write = func(path, text string) error { return atomicfile.WriteDurable(path, text, 0) }
	}
	if err := write(path, text); err != nil {
		return err
	}
	if info, err := os.Stat(path); err == nil {
		// As a parse of the file would give them: whose they are is not in it
		// (a reader says: eachOwner, readOwnerStrict).
		kept := make([]*Task, len(tasks))
		for i, t := range tasks {
			kept[i] = t.Clone()
			kept[i].Owner = taskmodel.SharedOwner
		}
		parsed.files[path] = parsedFile{info: info, tasks: kept, ok: true, used: time.Now()}
	}
	return nil
}

// writeFile: writeTasks, for a write of the store's (writeLocked), which a
// test may stop at any of its files (stops).
func (s *Store) writeFile(path string, tasks []*Task, text string, durable bool) error {
	if s.stops != nil {
		if err := s.stops(path); err != nil {
			return err
		}
	}
	return writeTasks(path, tasks, text, durable, s.synced())
}

// StopEach: stop is asked before each task file of a write (stops): what
// the wiki's tests stop a write at, to see it lose no task. Never set
// outside tests.
func (s *Store) StopEach(stop func(path string) error) { s.stops = stop }

// forget: path is no longer the file that was parsed (it is gone).
func forget(path string) {
	parsed.Lock()
	delete(parsed.files, path)
	parsed.Unlock()
	changed(path)
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

// holds: path is known to hold exactly tasks (as it was parsed or written,
// and it is that file still): a write of them changes nothing, and needs
// neither the file read nor the tasks encoded to find that out. A large
// file whose tasks a write didn't touch (the closed tasks, when an open one
// changes) costs a comparison.
func holds(path string, tasks []*Task) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	parsed.Lock()
	defer parsed.Unlock()
	f, hit := parsed.files[path]
	if !hit || !f.ok || len(f.tasks) != len(tasks) ||
		!os.SameFile(f.info, info) || !f.info.ModTime().Equal(info.ModTime()) || f.info.Size() != info.Size() {
		return false
	}
	for i, t := range tasks {
		if !t.Same(f.tasks[i]) {
			return false
		}
	}
	return true
}

// changes counts the writes of task files and registries since Zonewiki
// started, each under the folder it is in (a list's, an owner's _tasks/;
// a registry under its own path), so that a page can ask whether the tasks
// it holds are still what the server has (Word) without fetching them, and
// isn't told of a write to a list it doesn't show.
var changes = struct {
	sync.Mutex
	in map[string]int64
}{in: map[string]int64{}}

var started = time.Now().UnixNano()

// changed: a file at path was written or removed.
func changed(path string) {
	changes.Lock()
	changes.in[filepath.Dir(path)]++
	changes.Unlock()
}

// Place: tasks a view holds: owner's in one list ("" none: an Inbox), or
// with Every all of owner's.
type Place struct {
	Owner Owner
	List  string
	Every bool
}

// Word: a word that is another one after any write of a task file of
// places or of their owners' registries, and after a restart. Not after a
// file changed by hand, nor after a write to a list that isn't among them,
// nor after one to a place they don't see: their browser has nothing to load.
func (s *Store) Word(who asker.Asker, places []Place) string {
	changes.Lock()
	defer changes.Unlock()
	var n int64
	counted := map[string]bool{}
	add := func(dir string) {
		if !counted[dir] {
			counted[dir] = true
			n += changes.in[dir]
		}
	}
	for _, p := range places {
		base := s.Dir(p.Owner)
		add(base) // the owner's registry is there, and their tasks in no list
		if !p.Every {
			add(s.dirOf(p.Owner, p.List))
			continue
		}
		for dir := range changes.in {
			if strings.HasPrefix(dir, base+string(filepath.Separator)) {
				add(dir)
			}
		}
	}
	return strconv.FormatInt(started, 36) + "-" + strconv.FormatInt(n, 10)
}

// Stamp: a word that is another one when a file changed that the counts of
// user's tasks are read from: the registries they read, the open tasks,
// this month's closed ones and last month's archives (RecentClosed), of
// every folder. By the files' times and sizes, so a change by hand counts
// as one of Zonewiki's does. It costs a look at each file, not a read.
func (s *Store) Stamp(user asker.Asker) string {
	last := s.Now().AddDate(0, -1, 0).Format("2006-01")
	var b strings.Builder
	add := func(path string) {
		if info, err := os.Stat(path); err == nil {
			b.WriteString(strconv.FormatInt(info.ModTime().UnixNano(), 36))
			b.WriteByte(':')
			b.WriteString(strconv.FormatInt(info.Size(), 36))
		}
		b.WriteByte(' ')
	}
	var places []Place
	for _, o := range s.Owners(user) {
		places = append(places, Place{Owner: o, Every: true})
		add(s.ListsPath(o))
		for _, d := range s.dirs(user, o) {
			b.WriteString(filepath.Base(d))
			b.WriteByte('=')
			add(openIn(d))
			add(closedIn(d))
			add(archiveIn(d, last))
		}
	}
	// Zonewiki's own writes by their count too (Word): two of them within one
	// tick of the file system's clock that leave a file its size are two.
	return b.String() + s.Word(user, places)
}

// ---- years ----

var yearRE = regexp.MustCompile(`^\d{4}$`)

// ClosedYear: the year a closed task belongs to ("" when unusable).
func ClosedYear(t *Task) string {
	if year := t.ClosedAt; len(year) >= 4 && yearRE.MatchString(year[:4]) {
		return year[:4]
	}
	return ""
}

// CurrentYear: this year, as the files name it.
func (s *Store) CurrentYear() string { return s.Now().Format("2006") }

// PastYear: the task's completion year when it is before this one (its
// archive's), else "" (the current closed file).
func (s *Store) PastYear(t *Task) string { return pastYearOf(t, s.CurrentYear()) }

func pastYearOf(t *Task, current string) string {
	if y := ClosedYear(t); y != "" && y < current {
		return y
	}
	return ""
}

var monthRE = regexp.MustCompile(`^\d{4}-\d{2}$`)

// pastMonthOf: the month a closed task is archived under ("2026-03") when
// it was closed before the month current, else "" (the current closed
// file, closed.json, which also takes a task without a usable date). The
// closed tasks are filed by month so that completing one writes a month's
// tasks, not a year's: in a large wiki that file is megabytes, written
// whole, and kept whole in git, at every completion.
func pastMonthOf(t *Task, current string) string {
	if m := t.ClosedAt; len(m) >= 7 && monthRE.MatchString(m[:7]) && m[:7] < current {
		return m[:7]
	}
	return ""
}

// currentMonth: this month, as the files name it.
func (s *Store) currentMonth() string { return s.Now().Format("2006-01") }

// ---- reading what a user sees ----

// ReadOpenStrict: the open tasks user sees, read for a write.
func (s *Store) ReadOpenStrict(user asker.Asker) ([]*Task, error) {
	var err error
	tasks := eachOwner(s.Owners(user), func(o Owner) []*Task {
		l, e := s.openOf(user, o, true)
		err = cmp.Or(err, e)
		return l
	})
	return tasks, err
}

// readOpen: the open tasks user sees (shared and their own); not one whose
// newer copy is in a closed file of its owner's (twice).
func (s *Store) readOpen(user asker.Asker) []*Task {
	return eachOwner(s.Owners(user), func(o Owner) []*Task {
		tasks := s.lenient(user, s.openOf)(o)
		if two := s.twice(user, o); two != nil {
			tasks = slices.DeleteFunc(tasks, func(t *Task) bool { return two[t.ID] })
		}
		return tasks
	})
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
	s.view.RLock()
	defer s.view.RUnlock()
	return s.readOpen(user)
}

// All: every task user sees, archived ones too, one snapshot.
func (s *Store) All(user asker.Asker) []*Task {
	s.view.RLock()
	defer s.view.RUnlock()
	return slices.Concat(s.readOpen(user), s.readClosed(user), s.readArchived(user, s.Owners(user)))
}

// Every: every task of every owner (Task.Owner says whose), for what keeps
// all of them and filters by user later (the search index).
func (s *Store) Every() []*Task {
	s.view.RLock()
	defer s.view.RUnlock()
	return s.EveryLocked()
}

func (s *Store) EveryLocked() []*Task {
	owners := s.EveryOwner()
	return slices.Concat(eachOwner(owners, s.lenient(Everyone, s.openOf)), eachOwner(owners, s.lenient(Everyone, s.closedOf)),
		s.readArchived(Everyone, owners))
}

// Find: the task id among every owner's (Task.Owner says whose; the caller
// asks who may see it), nil for none: the open and this month's closed ones
// first, the archives only for one that isn't there. Without one of that id
// as it is, one whose id is it in another case: a folder named by the id is
// that task's on a file system that ignores case (macOS, Windows), so who
// asks by it is asked about that task.
func (s *Store) Find(id string) *Task {
	s.view.RLock()
	defer s.view.RUnlock()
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

// IDsLocked: the ids of every owner's tasks, in lower case, so a restored
// or imported task never takes one another file has, in any case (their
// files' folders would be one on a file system that ignores case): look an
// id up in lower case.
func (s *Store) IDsLocked() map[string]bool {
	ids := map[string]bool{}
	for _, t := range s.EveryLocked() {
		ids[strings.ToLower(t.ID)] = true
	}
	return ids
}

// ClosedInYear: the Closed view of one year, of the tasks user sees
// (this year's view takes tasks without a usable date too).
func (s *Store) ClosedInYear(user asker.Asker, year string) []*Task {
	current := s.CurrentYear()
	s.view.RLock()
	// The current file (this month's, and what has no usable date) and the
	// year's archives.
	tasks := s.readClosed(user)
	tasks = append(tasks, eachOwner(s.Owners(user), func(o Owner) []*Task {
		l, _ := s.readFiles(user, o, false, func(dir string) ([]string, error) {
			return slices.DeleteFunc(archivesIn(dir), func(p string) bool { return archiveYear(p) != year }), nil
		})
		return l
	})...)
	s.view.RUnlock()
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
	s.view.RLock()
	for _, t := range s.readClosed(user) {
		if in(t) && pastYearOf(t, current) != "" {
			years[ClosedYear(t)] = true
		}
	}
	for _, o := range s.Owners(user) {
		for _, p := range s.archives(user, o) {
			for _, t := range ReadLenient(p) {
				if t.Owner = o; in(t) {
					years[archiveYear(p)] = true
					break
				}
			}
		}
	}
	s.view.RUnlock()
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
	return unique(append(tasks, l...)), nil
}

// readOwnerStrict: owner's open tasks and every closed one, read for a
// write (ErrCorrupt when a file or a lists folder is unreadable), marked
// as owner's. Which folder goes to the log, not to whoever asked.
func (s *Store) readOwnerStrict(who asker.Asker, owner Owner) (active, closed []*Task, err error) {
	if _, err = s.listedDirs(owner); err != nil {
		oplog.Logf("task files: %v", err)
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

// OwnerTasksStrict: owner's open tasks and every closed one, of every
// folder of theirs, read strictly (ErrCorrupt when a file is unreadable):
// for what says whether owner holds any.
func (s *Store) OwnerTasksStrict(owner Owner) (open, closed []*Task, err error) {
	return s.readOwnerStrict(Everyone, owner)
}

// ReadForWriteLocked: the open tasks and every closed task user sees
// (shared and their own), read for a write.
func (s *Store) ReadForWriteLocked(user asker.Asker) (active, closed []*Task, err error) {
	s.scope = nil
	active, closed = []*Task{}, []*Task{}
	for _, o := range s.Owners(user) {
		a, c, err := s.readOwnerStrict(user, o)
		if err != nil {
			return nil, nil, err
		}
		active, closed = append(active, a...), append(closed, c...)
	}
	return active, closed, nil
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
		return s.ReadForWriteLocked(user)
	}
	s.scope = map[string]bool{}
	if active, err = s.ReadOpenStrict(user); err != nil {
		return nil, nil, err
	}
	l := &closedLook{s: s, ids: ids, closed: []*Task{}, found: map[string]bool{}} // an id counts once, wherever else it is too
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
		if err := l.look(archivesOf(current), true); err != nil {
			return nil, nil, err
		}
	}
	active, closed = oneOfTwo(active, l.closed)
	return active, closed, nil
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

// archivesOf: the archives beside the files current, the newest first.
func archivesOf(current []closedFile) []closedFile {
	var archives []closedFile
	for _, f := range current {
		for _, p := range archivesIn(filepath.Dir(f.path)) {
			archives = append(archives, closedFile{p, f.owner})
		}
	}
	sort.SliceStable(archives, func(i, j int) bool { return filepath.Base(archives[i].path) > filepath.Base(archives[j].path) })
	return archives
}

// closedLook: ReadTasksForWriteLocked's look for the tasks ids among the
// closed ones: those found so far, and the closed tasks read.
type closedLook struct {
	s      *Store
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
		kept, _, ok := peekFile(f.path)
		if !ok || !slices.ContainsFunc(kept, func(t *Task) bool { return l.ids[t.ID] && (!archive || !l.found[t.ID]) }) {
			continue
		}
		tasks, err := ReadStrict(f.path)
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
			lookAt(closedIn(d), o, func(t *Task) { old = old || pastMonthOf(t, current) != "" })
			if old {
				return true
			}
		}
	}
	return false
}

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
		if strings.HasPrefix(f.path, in) && !holds(f.path, f.tasks) {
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
			order = append(append(order, closedIn(d)), archivesIn(d)...)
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
			if s.scope == nil || !exists(p) {
				fresh = append(fresh, p)
			} else {
				there, err := ReadStrict(p)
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
		if !reformat && holds(f.path, f.tasks) {
			continue
		}
		old, exists, ok := peekFile(f.path)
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
		if !reformat && holds(f.path, f.tasks) {
			continue
		}
		old, _, _ := peekFile(f.path)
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
		if holds(f.path, f.tasks) {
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
		if s.mayWrite(user, o) != nil && refiledOnly(o, files) {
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
func refiledOnly(owner Owner, files []planned) bool {
	now, to := map[string]*Task{}, map[string]*Task{}
	for _, f := range files {
		if f.owner != owner {
			continue
		}
		kept, exists, ok := peekFile(f.path)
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
			forget(f.path)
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
			moved = moved || pastMonthOf(t, s.currentMonth()) != "" && !exists(archiveIn(s.dirOf(o, t.List), pastMonthOf(t, s.currentMonth())))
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
	s.Release() // every file is written: readers don't wait for git (CommitFiles)
	if _, err := s.Commit("", msg, s.Touched(), changed...); err != nil {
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
	changed, _ := s.writePlanned(append(s.planOpen(Everyone, owner, active, false), more...), slices.Concat(active, closed), reformat, false)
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
			if p := filepath.Join(d, last); exists(p) {
				files = append(files, p)
			}
			for _, p := range files {
				lookAt(p, o, func(t *Task) {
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
func lookAt(path string, owner Owner, fn func(*Task)) {
	tasks, _, ok := peekFile(path)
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
			for _, p := range archivesIn(d) {
				if archiveYear(p) == year {
					files = append(files, p)
				}
			}
			for _, p := range files {
				lookAt(p, o, func(t *Task) {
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
		if t := TaskIn(f.path, f.id, f.owner); t != nil {
			page = append(page, t)
		}
	}
	return page, len(all)
}

// Look shows fn each task of the task file at path, owner's, without a copy
// (lookAt): for who keeps something of each and not the task (the search's
// records). False when the file is not there or can't be read.
func Look(path string, owner Owner, fn func(*Task)) bool {
	_, _, ok := peekFile(path)
	if ok {
		lookAt(path, owner, fn)
	}
	return ok
}

// TaskIn: the task id of the task file at path, owner's, as a copy; nil
// when the file doesn't hold it (any more).
func TaskIn(path, id string, owner Owner) *Task {
	tasks, _, ok := peekFile(path)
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
			lookAt(closedIn(d), o, func(t *Task) {
				if !openNewer(two, closedIn(d), t) {
					count(t)
				}
			})
			for _, p := range archivesIn(d) {
				if archiveYear(p) == year {
					lookAt(p, o, count)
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
		dirs, err := s.listedDirs(o)
		if err != nil {
			oplog.Logf("task files: %v", err)
			return nil, nil, ErrCorrupt
		}
		a, err := readDirs(dirs, true, oneFile(openIn))
		if err != nil {
			return nil, nil, err
		}
		c, err := readDirs(dirs, true, func(dir string) ([]string, error) {
			archives, err := archivesListed(dir)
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
