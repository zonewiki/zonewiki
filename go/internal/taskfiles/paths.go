// Where a store's task files are: the folders of the owners and lists,
// the open, closed and archive files in them, finding and reading them;
// and the years and months a closed file is named by.

package taskfiles

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"zonewiki/internal/asker"
	"zonewiki/internal/oplog"
	"zonewiki/internal/storage"
)

// ---- where the files are ----

// Dir: the folder of owner's task files: _tasks/ in owner's Folder (the
// main/ for the shared tasks, taskmodel.SharedOwner()), such as
// ~/<user>/home/_tasks/ for a user's private ones (taskmodel.UserOwner)
// and <group>/_tasks/ for a group's (taskmodel.SpaceOwner).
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
		return Owner{}, false
	}
	if n := len(dir); n >= 3 && dir[n-2] == ListsDirName && dir[n-3] == DirName && listDirRE.MatchString(dir[n-1]) {
		dir = dir[:n-2]
	}
	if n := len(dir); n == 0 || dir[n-1] != DirName {
		return Owner{}, false
	}
	return s.ownerOfFolder(dir[:len(dir)-1])
}

// ownerOfFolder: whose task folder is in the folder of the names dir
// (FolderOwner; none, the top, as FolderOwner reads ""): the store knows
// no layout, so _tasks/ at the top is whoever FolderOwner says "" is (the
// shared owner's in today's one store, no one's where main is a folder of
// its own). No one's where a name is empty ("/_tasks/…", "a//_tasks/…"),
// which no folder is.
func (s *Store) ownerOfFolder(dir []string) (Owner, bool) {
	if slices.Contains(dir, "") {
		return Owner{}, false
	}
	return s.FolderOwner(strings.Join(dir, "/"))
}

// ListFolderNameable: a list called name gets a folder the store names
// (storage.CleanRel; not git~1 or zone~2), so its tasks can be read and
// written: a new list's name is checked by it (tasksyntax.CheckListName).
func ListFolderNameable(name string) bool { return storage.CleanRel(DirName + "/" + name) }

// TaskRel: rel is a task file (FileOwner's: an owner's or a list's open
// tasks, closed ones, an archive) or an owner's registry (ListsOwner's),
// of an owner folderOwner reads a folder as (Store.FolderOwner's): the
// files a store's name rules take under a _tasks folder, beside the
// uploads in a task's files (the wiki's file rule, access's fileOK).
func TaskRel(rel string, folderOwner func(folder string) (Owner, bool)) bool {
	s := &Store{FolderOwner: folderOwner}
	_, file := s.FileOwner(rel)
	_, registry := s.ListsOwner(rel)
	return file || registry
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
// (readOwnerStrict: a write, a start's filing) asks taskFoldersOf for its
// error. whole: every one could be listed; why not is logged. A folder of a dot name (an
// editor's, a repository) is no list's (listDirRE) and none of them.
func (s *Store) dirs(who asker.Asker, owner Owner) (dirs []string, whole bool) {
	f, _ := s.taskFoldersOf(owner)
	dotName := func(p string) bool { return strings.HasPrefix(path.Base(filepath.ToSlash(p)), ".") }
	whole = f.unlisted == nil
	if rel, err := s.relOf(s.Dir(owner)); err == nil && (f.failed == nil || onlyDotNames(f.failed, rel)) {
		whole = !slices.ContainsFunc(f.linkedDirs, func(rel string) bool { return !dotName(rel) })
	}
	if err := f.untold(); err == nil || !whole {
		s.saidUnlisted(owner, err)
	}
	return slices.DeleteFunc(f.dirs, dotName), whole
}

// onlyDotNames: err is a listing's that left out only folders of a dot name
// below folder, which hold no task file (a .git, which no store names).
func onlyDotNames(err error, folder string) bool {
	sk, ok := storage.SkippedOf(err)
	return ok && len(sk.Folders) == len(sk.Entries) && !slices.ContainsFunc(sk.Folders, func(rel string) bool {
		inside, below := strings.CutPrefix(rel, folder+"/")
		return !below || !strings.Contains("/"+inside, "/.")
	})
}

// taskFolders: an owner's task folders as one walk of the store found
// them: Dir, then each list's folder, A–Z; what lies in them by rel, each
// with its stamp (a link as one); and each folder's archives, the links in
// an archive's name apart (linked): what a view's Stamp looks at and a
// write's Files lists, without a look or a listing more. unlisted: why a
// folder of them couldn't be listed, a link in its place too; a link in
// place of a file in one is no folder (FilesApart). failed: the walk's own
// error; link: that of the first link met, wherever it is;
// linkedDirs: the rels of those in the place of a folder.
type taskFolders struct {
	dirs             []string
	files            map[string]storage.Entry
	archived, linked map[string][]string
	unlisted         error
	linkedDirs       []string
	failed, link     error
}

// err: taskFoldersOf's error of f.
func (f taskFolders) err() error { return cmp.Or(f.failed, f.link) }

// untold: why not every task file of f can be told: err, or a link in an
// archive's name, which no list's folder need hold.
func (f taskFolders) untold() error {
	err := f.err()
	for _, d := range f.dirs {
		if links := f.linked[d]; err == nil && len(links) > 0 {
			err = linkedErr(links[0])
		}
	}
	return err
}

// taskFoldersOf: owner's task folders (taskFolders), by one walk of the
// store's Entries, which hands out a link as one and names a folder it
// couldn't list; the error of a lists folder that is there and can't be
// listed or holds a link. A list's folder is one that holds something (as
// git keeps folders). None for the zero Owner, refused (ErrNoOwner).
func (s *Store) taskFoldersOf(owner Owner) (taskFolders, error) {
	if err := owner.Check(); err != nil {
		return taskFolders{unlisted: err, failed: err}, err
	}
	out := taskFolders{dirs: []string{s.Dir(owner)}, files: map[string]storage.Entry{}, archived: map[string][]string{}, linked: map[string][]string{}}
	lists := filepath.Join(s.Dir(owner), ListsDirName)
	rel, err := s.relOf(lists)
	if err != nil {
		out.unlisted, out.failed = err, err
		return out, err
	}
	var folder error // the first link in a folder's place
	// The lists folder's own entry too (In its owner's folder): a link there
	// is under no folder Under walks.
	in := storage.In(path.Dir(rel)).And(storage.Under(rel))
	err = s.Storage().Entries(context.Background(), in, func(e storage.Entry) bool {
		inside, ok := strings.CutPrefix(e.Rel, rel+"/")
		if e.Kind == storage.KindLink && (ok || e.Rel == rel) {
			out.link = cmp.Or(out.link, linkedErr(e.Rel))
			if !ok || !strings.Contains(inside, "/") {
				folder = cmp.Or(folder, linkedErr(e.Rel))
				out.linkedDirs = append(out.linkedDirs, e.Rel)
			}
		}
		out.files[e.Rel] = e
		if name, below, _ := strings.Cut(inside, "/"); ok && below != "" {
			if dir := filepath.Join(lists, name); !slices.Contains(out.dirs, dir) {
				out.dirs = append(out.dirs, dir)
			}
		}
		if base := path.Base(e.Rel); strings.HasPrefix(base, "closed-") && archiveNameRE.MatchString(base) {
			p := filepath.Join(s.Root(), filepath.FromSlash(e.Rel))
			if dir := filepath.Dir(p); e.Kind == storage.KindLink {
				out.linked[dir] = append(out.linked[dir], p)
			} else {
				out.archived[dir] = append(out.archived[dir], p)
			}
		}
		return true
	})
	slices.Sort(out.dirs[1:])
	out.unlisted, out.failed = cmp.Or(err, folder), err
	return out, out.err()
}

// archives: the archives in the folder dir as the walk found them
// (archivesListed's answer), sorted; the error of a walk that failed, or
// of a link in an archive's name.
func (f taskFolders) archives(dir string) ([]string, error) {
	out := slices.Clone(f.archived[dir])
	sort.Strings(out)
	if links := f.linked[dir]; len(links) > 0 {
		return out, cmp.Or(f.failed, linkedErr(links[0]))
	}
	return out, f.failed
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
func (s *Store) archivesIn(dir string) []string {
	out, _ := s.archivesListed(dir)
	return out
}

// archivesListed: archivesIn, and the error of a folder that is there and
// can't be listed (none where there is no such folder), or holds a link in
// an archive's name (the store reads through none): its archives are not
// among them. Through the store's Entries.
func (s *Store) archivesListed(dir string) ([]string, error) {
	rel, err := s.relOf(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	var link error
	err = s.Storage().Entries(context.Background(), storage.In(rel), func(e storage.Entry) bool {
		name := path.Base(e.Rel)
		switch {
		case !archiveNameRE.MatchString(name):
		case e.Kind == storage.KindLink:
			link = cmp.Or(link, fmt.Errorf("%s: a link, which the store reads through none", e.Rel))
		default:
			out = append(out, filepath.Join(dir, name))
		}
		return true
	})
	sort.Strings(out)
	return out, errors.Join(err, link)
}

// archivesRead: archivesListed for a reader: no error where all that
// couldn't be listed has a dot name (onlyDotNames); another is logged
// (saidUnread).
func (s *Store) archivesRead(dir string) ([]string, error) {
	out, err := s.archivesListed(dir)
	if rel, _ := s.relOf(dir); onlyDotNames(err, rel) {
		err = nil
	}
	s.saidUnread(dir, err)
	return out, err
}

// archives: every archive of owner's, of every folder.
func (s *Store) archives(who asker.Asker, owner Owner) []string {
	var out []string
	dirs, _ := s.dirs(who, owner)
	for _, d := range dirs {
		out = append(out, s.archivesIn(d)...)
	}
	return out
}

// File: a task file, whose it is, and its stamp as the walk that listed
// it found it (storage.Stamp's String): "" where the walk met no such
// file, a word that never repeats (Unsaid) where a link is in its place,
// which the store reads through none.
type File struct {
	Path  string
	Owner Owner
	At    string
	Link  bool // a link is in its place
}

// Unsaid: a word that is never handed out twice, for a file or a state
// that couldn't be looked at: a key made with it never repeats, so a
// cache never takes a state it can't read for unchanged.
func (s *Store) Unsaid() string {
	return "!" + strconv.FormatInt(time.Now().UnixNano(), 36) + "-" + strconv.FormatInt(s.unsaid.Add(1), 36)
}

// linkedErr: why a link at path or rel isn't read.
func linkedErr(at string) error {
	return fmt.Errorf("%s: a link, which the store reads through none", at)
}

// Files: every task file of owners, of every folder: open, closed,
// archives, each with its stamp from the same walk (File.At), so a cache
// keyed by them looks at no file again. Where a lists folder or a list's folder can't be listed, the
// files of the folders that can and the error, which names the folder
// (for the log; the caller says ErrCorrupt): what goes over all of them (a
// rename, the filing in #general) stops, and doesn't go on over the tasks
// it can find.
func (s *Store) Files(owners []Owner) ([]File, error) {
	out, _, stops := s.walkFiles(owners)
	for _, o := range owners {
		if err := stops[o]; err != nil {
			return out, err
		}
	}
	return out, nil
}

// FilesApart: Files, with the error of each owner a folder of whose
// couldn't be listed: their tasks aren't all among the files, everyone
// else's are. A link in the place of one file (File.Link) isn't one: it is
// that file which can't be read.
func (s *Store) FilesApart(owners []Owner) (out []File, unlisted map[Owner]error) {
	out, unlisted, _ = s.walkFiles(owners)
	return out, unlisted
}

// walkFiles: FilesApart, and stops: why Files stops, by the owner: a folder
// that couldn't be listed, or a link anywhere among the lists' folders or
// in an archive's name.
func (s *Store) walkFiles(owners []Owner) (out []File, unlisted, stops map[Owner]error) {
	unlisted, stops = map[Owner]error{}, map[Owner]error{}
	for _, o := range owners {
		folders, stop := s.taskFoldersOf(o)
		for _, d := range folders.dirs {
			archives, err := folders.archives(d)
			stop = cmp.Or(stop, err)
			for _, p := range slices.Concat([]string{openIn(d), closedIn(d)}, archives, folders.linked[d]) {
				at, link := s.walkStamp(folders, p)
				out = append(out, File{Path: p, Owner: o, At: at, Link: link})
			}
		}
		if folders.unlisted != nil {
			unlisted[o] = folders.unlisted
		}
		if stop != nil {
			stops[o] = stop
		}
	}
	return out, unlisted, stops
}

// walkStamp: the stamp of the file p as the walk folders found it (File.At),
// and whether a link is there.
func (s *Store) walkStamp(folders taskFolders, p string) (at string, link bool) {
	rel, _ := s.relOf(p)
	switch e, ok := folders.files[rel]; {
	case !ok:
		return "", false
	case e.Kind == storage.KindLink:
		return s.Unsaid(), true
	default:
		return e.At.String(), false
	}
}

// unique: tasks with one of those that have the same id, the newer
// (newer), where the first of them was; of two as new as each other, the
// one on a list lists.json has (listed), where the other isn't: a list's
// rename stopped beside lists.json; else the first. One task in two files is a write
// that stopped between them (a task moves to another list's folder: its
// new file is written first, so nothing is lost); the next write of these
// tasks drops the other.
func unique(tasks []*Task, listed func(*Task) bool) []*Task {
	at := make(map[string]int, len(tasks))
	out := tasks[:0]
	for _, t := range tasks {
		if i, ok := at[t.ID]; ok && t.ID != "" {
			if newer(t, out[i]) || !newer(out[i], t) && t.List != out[i].List && listed(t) && !listed(out[i]) {
				out[i] = t
			}
			continue
		}
		at[t.ID] = len(out)
		out = append(out, t)
	}
	return out
}

// listedOf: whether owner's registry has a task's list (unique's listed),
// read once, where it is first asked; false for every task where it isn't
// there or can't be read.
func (s *Store) listedOf(owner Owner) func(*Task) bool {
	lists := sync.OnceValue(func() *Registry { return s.ReadLists(owner) })
	return func(t *Task) bool { return lists().Find(t.List) != nil }
}

// newer: a is a later state of its task than b, the same task found in two
// files (a write that stopped between them, the file that gains a task
// written before the one that loses it): the one whose history goes on from
// the other's (goesOn), whatever the times say, as the clock may have been
// set back between two changes. Where that tells nothing (histories that
// parted, or that say the same): by the time of the last change, then by how
// many changes it has, then the closed one.
func newer(a, b *Task) bool {
	if on := goesOn(a, b); on != goesOn(b, a) {
		return on
	}
	la, lb := lastChange(a), lastChange(b)
	if la != lb {
		return la > lb
	}
	if len(a.History) != len(b.History) {
		return len(a.History) > len(b.History)
	}
	return !a.IsOpen() && b.IsOpen()
}

// goesOn: a's history has b's last change; both do where they end alike. The
// last alone is looked for: a history is capped, so older ones may be gone
// from a's (tasklogic.CapHistory keeps the last). Not found where a write
// described the task once more and closed it (or reopened it): the entry
// before only got a new time (logDescribed in package tasks), and the copies
// look like two that parted, one described again and the other closed.
func goesOn(a, b *Task) bool {
	if len(b.History) == 0 {
		return len(a.History) > 0
	}
	return slices.Contains(a.History, b.History[len(b.History)-1])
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
// Those without an id are each a task of its own (unique).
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
		if c := shut[key(t)]; c != nil && t.ID != "" {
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
// closed ones are looked through, not copied. What can't be read here is
// not said: a copy too many leaves no task out.
func (s *Store) twice(who asker.Asker, owner Owner) map[string]bool {
	var shut map[string]*Task
	dirs, _ := s.dirs(who, owner)
	for _, d := range dirs {
		kept, _, _ := s.peekFile(closedIn(d))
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
		kept, _, _ := s.peekFile(openIn(d))
		for _, t := range kept {
			if c := shut[t.ID]; c != nil && t.ID != "" {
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
// the current files, and their archived ones, of every folder, as a reader
// takes them, and whether that is all of them (readFiles).
func (s *Store) openOf(who asker.Asker, owner Owner) (tasks []*Task, whole bool) {
	tasks, whole = s.readFiles(who, owner, oneFile(openIn))
	inOrderMade(tasks)
	return tasks, whole
}

// openStrict: owner's open tasks of the folders dirs, read for a write.
func (s *Store) openStrict(owner Owner, dirs []string) ([]*Task, error) {
	tasks, err := s.readDirs(owner, dirs, true, oneFile(openIn))
	inOrderMade(tasks)
	return tasks, err
}

// inOrderMade sorts open tasks in the order they were made, as one file
// kept them (a new task is its file's last): what shows tasks newest first
// goes by this order where two were made in the same second. A file may
// have another (a task moved into it or reopened stands where the write put
// it, not by when it was made), until the next write of who writes there.
func inOrderMade(tasks []*Task) {
	slices.SortStableFunc(tasks, func(a, b *Task) int { return cmp.Compare(a.CreatedAt, b.CreatedAt) })
}

func (s *Store) closedOf(who asker.Asker, owner Owner) (tasks []*Task, whole bool) {
	return s.readFiles(who, owner, oneFile(closedIn))
}
func (s *Store) archivedOf(who asker.Asker, owner Owner) (tasks []*Task, whole bool) {
	return s.readFiles(who, owner, s.archivesRead)
}

// oneFile: the file named of each folder, for readFiles.
func oneFile(name func(dir string) string) func(dir string) ([]string, error) {
	return func(dir string) ([]string, error) { return []string{name(dir)}, nil }
}

// readFiles: the tasks of owner's files that files names in each folder
// (dirs), each once; what can't be read is no task. Every task in
// a folder of owner's is seen by who sees owner's place: who sees a task is
// where it is kept. whole: nothing couldn't be read or listed; a file that
// isn't there is nothing left out.
func (s *Store) readFiles(who asker.Asker, owner Owner, files func(dir string) ([]string, error)) (tasks []*Task, whole bool) {
	dirs, listed := s.dirs(who, owner)
	tasks, err := s.readDirs(owner, dirs, false, files)
	return tasks, listed && err == nil
}

// readDirs: readFiles of the folders dirs, owner's. A file that is there
// but unreadable, or a folder files can't list, is ErrCorrupt: strict,
// with no tasks (the folder logged), else with those of the others.
func (s *Store) readDirs(owner Owner, dirs []string, strict bool, files func(dir string) ([]string, error)) ([]*Task, error) {
	tasks := []*Task{}
	var left error // what a lenient read left out
	for _, d := range dirs {
		paths, err := files(d)
		if err != nil {
			if left = ErrCorrupt; strict {
				oplog.Logf("task files: %v", err)
				return nil, left
			}
		}
		for _, p := range paths {
			l, whole := s.ReadLenient(p)
			if !whole {
				if left = ErrCorrupt; strict {
					return nil, left
				}
			}
			tasks = append(tasks, l...)
		}
	}
	return unique(tasks, s.listedOf(owner)), left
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

// IsTaskFile: a file (relative to the wiki) in a tasks folder, the shared
// one or a user's.
func IsTaskFile(fp string) bool {
	return strings.HasPrefix(fp, DirName+"/") || strings.Contains(fp, "/"+DirName+"/")
}
