// Reading and writing one task file: the parse cache, strict and lenient
// reads, a write, the change counts, and the words a page asks with.

package taskfiles

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"zonewiki/internal/asker"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// ---- reading and writing a file ----

// What a file held when it was last parsed: every page view reads the open
// tasks (the Tasks links' count), and a write reads every file, so a file
// is parsed once and handed out as copies until it changes. The store says
// when it did: the file's stamp (storage.Stamp: its change time, size and
// inode on a disk), which a write of Zonewiki's and an edit by hand both
// change.
type parsedFile struct {
	at    storage.Stamp // the stamp of the read it was parsed from
	tasks []*Task
	ok    bool      // it held a list of tasks
	used  time.Time // when it was last read
}

// parsedFiles: a store's parsed files by rel (the Store's field): one
// store's own, as two stores (every test's wiki) have files of one rel.
type parsedFiles struct {
	sync.Mutex
	files map[string]parsedFile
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

// Parsed: how many task files were parsed since Zonewiki started, by any
// store.
func Parsed() int64 { return parses.Load() }

// Looked: how many times the store looked at a task file (its cache
// asked, the file parsed or not): what a test counts to see a read go over
// the files once, not once per thing it looks for.
func (s *Store) Looked() int64 { return s.looked.Load() }

// ForgetParsed: nothing is kept parsed, as when Zonewiki starts.
func (s *Store) ForgetParsed() {
	s.parsed.Lock()
	clear(s.parsed.files)
	s.parsed.Unlock()
}

// KeepsParsed: the task file at path is kept parsed (it was read, and not
// forgotten since).
func (s *Store) KeepsParsed(path string) bool {
	rel, err := s.relOf(path)
	if err != nil {
		return false
	}
	s.parsed.Lock()
	defer s.parsed.Unlock()
	_, ok := s.kept(rel)
	return ok
}

// kept: the file rel as parsed, if it is kept (with s.parsed locked).
func (s *Store) kept(rel string) (parsedFile, bool) {
	f, ok := s.parsed.files[rel]
	return f, ok
}

// keep: rel parsed as f (with s.parsed locked).
func (s *Store) keep(rel string, f parsedFile) {
	if s.parsed.files == nil {
		s.parsed.files = map[string]parsedFile{}
	}
	s.parsed.files[rel] = f
}

// forgetOldArchives drops the archives nobody read for archiveKept (with
// s.parsed locked; when a file is parsed, which is when the cache grows).
func (s *Store) forgetOldArchives(now time.Time) {
	for rel, f := range s.parsed.files {
		if archiveNameRE.MatchString(path.Base(rel)) && now.Sub(f.used) > archiveKept {
			delete(s.parsed.files, rel)
		}
	}
}

// relOf: the file or folder p (a path in Root, as the store's methods take
// them) as the store names it; an error for one outside Root, which no
// store holds, and for a name the store won't name (storage.CleanRel: a
// list's folder "git~1" is git's own on some disk): the store hands out
// nothing of it, which is no "not there" (a write would replace what is
// in it).
func (s *Store) relOf(p string) (string, error) {
	rel, err := filepath.Rel(s.Root(), p)
	if err != nil || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("task files: %q is not in the wiki", p)
	}
	if rel = filepath.ToSlash(rel); !storage.CleanRel(rel) {
		return "", fmt.Errorf("task files: %q is a name the store won't name", rel)
	}
	return rel, nil
}

// fileRel: relOf of a task file or registry, and an error where the store
// doesn't take rel for one (TaskRel, the file rule's: an owner folder
// FolderOwner doesn't read back, a list folder listDirRE refuses): a file
// it won't hand out, never "not there".
func (s *Store) fileRel(p string) (string, error) {
	rel, err := s.relOf(p)
	if err != nil {
		return "", err
	}
	if !TaskRel(rel, s.FolderOwner) {
		return "", fmt.Errorf("task files: %q is no task file the store names", rel)
	}
	return rel, nil
}

// readFile: path's tasks as copies of their own (a caller may change them);
// exists: there is such a file to read, or whether there is couldn't be
// told; ok: it holds a list of tasks.
func (s *Store) readFile(path string) (tasks []*Task, exists, ok bool) {
	kept, exists, ok := s.peekFile(path)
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
// Read through the store (Storage): a file it couldn't look at or open (a
// link on the way, a folder in its place, no permission) is there and not
// ok, never "not there"; one parsed is kept by the stamp of the read that
// parsed it, not of the look before.
func (s *Store) peekFile(path string) (tasks []*Task, exists, ok bool) {
	tasks, _, exists, ok = s.peekFileAt(path)
	return tasks, exists, ok
}

// peekFileAt: peekFile, and the stamp of the read its tasks are from (the
// zero stamp where the file isn't there).
func (s *Store) peekFileAt(path string) (tasks []*Task, at storage.Stamp, exists, ok bool) {
	s.looked.Add(1)
	rel, err := s.fileRel(path)
	if err != nil {
		return nil, at, true, false
	}
	ctx := context.Background()
	info, err := s.Storage().Stat(ctx, rel)
	if err != nil {
		return nil, at, !errors.Is(err, storage.ErrNotExist), false
	}
	now := time.Now()
	s.parsed.Lock()
	defer s.parsed.Unlock()
	f, hit := s.kept(rel)
	if !hit || f.at != info.At {
		raw, at, err := s.readAll(ctx, rel)
		if err != nil {
			return nil, at, true, false
		}
		f = parsedFile{at: at}
		if strings.TrimSpace(string(raw)) != "" {
			f.tasks, f.ok = taskmodel.Parse(raw)
		}
		parses.Add(1)
		s.forgetOldArchives(now)
	}
	f.used = now
	s.keep(rel, f)
	return f.tasks, f.at, true, f.ok
}

// readAll: the bytes of the file rel, through the store, and its stamp as
// it was opened.
func (s *Store) readAll(ctx context.Context, rel string) ([]byte, storage.Stamp, error) {
	file, err := s.Storage().Open(ctx, rel)
	if err != nil {
		return nil, storage.Stamp{}, err
	}
	defer file.Close()
	raw, err := io.ReadAll(file)
	return raw, file.Info().At, err
}

// ReadStrict reads a task list for a write: a file that is there but
// unusable (empty, not JSON, not a list) is ErrCorrupt, never [].
func (s *Store) ReadStrict(path string) ([]*Task, error) {
	tasks, exists, ok := s.readFile(path)
	switch {
	case !exists:
		return []*Task{}, nil
	case !ok:
		return nil, ErrCorrupt
	}
	return tasks, nil
}

// ReadLenient reads a task list for reading: missing or unreadable is [].
func (s *Store) ReadLenient(path string) []*Task {
	tasks, _, ok := s.readFile(path)
	if !ok {
		return []*Task{}
	}
	return tasks
}

// WriteHeld: Write, for code that writes a task file on its own under
// Lock, the write in progress held first (Hold).
func (s *Store) WriteHeld(path string, tasks []*Task) error {
	s.Hold()
	text, err := taskmodel.Encode(tasks)
	if err != nil {
		return err
	}
	return s.writeTasks(path, tasks, text, false)
}

// synced: the store's writes sync a file's bytes (Synced).
func (s *Store) synced() bool { return s.Synced != nil && s.Synced() }

// Write writes a task list file, atomically, its bytes on disk before its
// rename when synced (ZONE_SYNC). No store keeps it parsed: the next read
// parses it.
func Write(path string, tasks []*Task, synced bool) error {
	text, err := taskmodel.Encode(tasks)
	if err != nil {
		return err
	}
	return writeTasksFile(path, text, false, synced)
}

// writeTasks writes a task file, atomically: tasks as text (their
// taskmodel.Encode). Every write of one of the store's passes here: the
// change is counted, and the file is known as parsed from then on (copies
// of tasks, by the stamp the store then gives it), so the next read
// doesn't parse what was just written (none where that look fails: it is
// parsed again).
func (s *Store) writeTasks(path string, tasks []*Task, text string, durable bool) error {
	rel, err := s.fileRel(path)
	if err != nil {
		return err
	}
	s.parsed.Lock()
	defer s.parsed.Unlock()
	delete(s.parsed.files, rel)
	if err := writeTasksFile(path, text, durable, s.synced()); err != nil {
		return err
	}
	if info, err := s.Storage().Stat(context.Background(), rel); err != nil {
		delete(s.basis, rel) // not known: read again
	} else {
		s.rebased(rel, info.At)
		// As a parse of the file would give them: whose they are is not in it
		// (a reader says: eachOwner, readOwnerStrict).
		kept := make([]*Task, len(tasks))
		for i, t := range tasks {
			kept[i] = t.Clone()
			kept[i].Owner = taskmodel.SharedOwner
		}
		s.keep(rel, parsedFile{at: info.At, tasks: kept, ok: true, used: time.Now()})
	}
	return nil
}

// writeTasksFile writes the task file path, atomically, and counts the
// change. It is written durably (atomicfile.WriteDurable) where durable (a
// write between owners: writePlanned, whose files are on disk in the order
// it writes them) or, where not synced, where it is new: a new file that a
// crash of the host left empty is refused by every write after
// (peekFile), a rewrite left so is on most disks flushed with its rename,
// and is cheap to lose. Where synced (ZONE_SYNC) its bytes are synced
// before the rename (WriteSynced), a new one's too, so it is never left
// empty; its folder is then synced by the write's Land
// (atomicfile.SyncDirs), not twice. The writes stay on the disk until the
// task writes land through the store (the storage plan's B6.3b2a).
func writeTasksFile(path, text string, durable, synced bool) error {
	changed(path)
	write := atomicfile.Write
	if synced {
		write = atomicfile.WriteSynced
	}
	if _, err := os.Stat(path); durable || !synced && errors.Is(err, os.ErrNotExist) {
		write = func(path, text string) error { return atomicfile.WriteDurable(path, text, 0) }
	}
	return write(path, text)
}

// writeFile: writeTasks, for a write of the store's (writeLocked), which a
// test may stop at any of its files (stops).
func (s *Store) writeFile(path string, tasks []*Task, text string, durable bool) error {
	if s.stops != nil {
		if err := s.stops(path); err != nil {
			return err
		}
	}
	return s.writeTasks(path, tasks, text, durable)
}

// StopEach: stop is asked before each task file of a write (stops): what
// the wiki's tests stop a write at, to see it lose no task. Never set
// outside tests.
func (s *Store) StopEach(stop func(path string) error) { s.stops = stop }

// forget: path is no longer the file that was parsed (it is gone).
func (s *Store) forget(path string) {
	if rel, err := s.relOf(path); err == nil {
		s.parsed.Lock()
		delete(s.parsed.files, rel)
		s.parsed.Unlock()
	}
	changed(path)
}

// exists: the store holds a file at path; the error where it couldn't
// look (a link on the way, a name it won't name), never "not there".
func (s *Store) exists(path string) (bool, error) {
	_, err := s.stat(path)
	if errors.Is(err, storage.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// stat: the file at path as the store looks at it (fileRel: a rel it
// won't name is an error).
func (s *Store) stat(path string) (storage.FileInfo, error) {
	rel, err := s.fileRel(path)
	if err != nil {
		return storage.FileInfo{}, err
	}
	return s.Storage().Stat(context.Background(), rel)
}

// holds: path is known to hold exactly tasks (as it was parsed or written,
// and it is that file still): a write of them changes nothing, and needs
// neither the file read nor the tasks encoded to find that out. A large
// file whose tasks a write didn't touch (the closed tasks, when an open one
// changes) costs a comparison.
func (s *Store) holds(path string, tasks []*Task) bool {
	info, err := s.stat(path)
	if err != nil {
		return false
	}
	rel := info.Rel
	s.parsed.Lock()
	defer s.parsed.Unlock()
	f, hit := s.kept(rel)
	if !hit || !f.ok || len(f.tasks) != len(tasks) || f.at != info.At {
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
// every folder. By the files' stamps (storage.Stamp), so a change by hand
// counts as one of Zonewiki's does; a file the store couldn't look at
// (other than not there) by a word that never repeats, so a page never
// takes a state it can't read for unchanged. It costs one walk of each
// owner's task folders (taskFoldersOf), whose entries carry the stamps:
// not a read, nor a look at each file again.
func (s *Store) Stamp(user asker.Asker) string {
	last := s.Now().AddDate(0, -1, 0).Format("2006-01")
	var b strings.Builder
	unsaid := func() string {
		return "!" + strconv.FormatInt(time.Now().UnixNano(), 36) + "-" + strconv.FormatInt(s.unsaid.Add(1), 36)
	}
	var places []Place
	for _, o := range s.Owners(user) {
		places = append(places, Place{Owner: o, Every: true})
		folders, err := s.taskFoldersOf(o)
		if err != nil {
			b.WriteString(unsaid())
		}
		add := func(path string) {
			rel, _ := s.relOf(path)
			switch e, ok := folders.files[rel]; {
			case ok && e.Kind == storage.KindLink:
				b.WriteString(unsaid())
			case ok:
				b.WriteString(e.At.String())
			}
			b.WriteByte(' ')
		}
		add(s.ListsPath(o))
		for _, d := range folders.dirs {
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
