// What the space a task or a list left keeps of it (docs/spec/tasks.md,
// Moved out), as the space a page left keeps it in Deleted Pages: a task
// moved to a list of another space stays with the space it left, as it
// was at the move (its fields, comments and history; its files in that
// space's history), listed under the list it left. No page, route or
// tool reads it back. A list that moves whole (Who sees…, Make shared…,
// Delete… into another space) is one entry.
//
// Kept in the space's _tasks/movedout.json (MovedOutName), written by the
// move's write before its first task file (taskfiles.Store.Leave), so a
// kill never leaves a task gone with nothing kept, and in its commit; a
// list nothing ever left has no such file. Nothing of the task after the
// move is ever written there.

package wiki

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// MovedOutName: the file of a space's Moved out, in its _tasks/.
const MovedOutName = "movedout.json"

// movedOutMost: the most entries a space's Moved out keeps (a list moved
// whole is one); a move out of a space whose Moved out has as many is
// refused, none dropped for it.
const movedOutMost = 1000

// The kinds of a Moved out entry: a task that moved alone, a list that
// moved whole with its tasks.
const (
	movedTask = "task"
	movedList = "list"
)

// movedOut: a space's Moved out as its file keeps it.
type movedOut struct {
	Entries []*movedEntry `json:"entries"`
}

// movedEntry: what a move took out of the space, as it was then: its
// kind, the list it is listed under (List, which follows the list's
// rename) and the one it left (Left), who moved it and when, where it went
// (To, an owner as text, and ToList), a list's settings and owners, and its
// tasks as their files had them. Files: each task's files then, by their
// paths in its folder of _tasks/files/, which the space's history holds at
// Commit, the commit it was at when the move was written (the one the
// move's commit follows).
type movedEntry struct {
	ID       string              `json:"id"`
	Kind     string              `json:"kind"`
	List     string              `json:"list"`
	Left     string              `json:"left"`
	By       string              `json:"by"`
	At       string              `json:"at"`
	To       string              `json:"to"`
	ToList   string              `json:"to_list"`
	Settings map[string]string   `json:"settings,omitempty"`
	Owners   []string            `json:"owners,omitempty"`
	Files    map[string][]string `json:"files,omitempty"`
	Commit   string              `json:"commit,omitempty"`
	Tasks    json.RawMessage     `json:"tasks"`
	tasks    []*Task
}

// isMovedOutFile: rel (slash-separated, in the wiki) is a space's Moved
// out, which no undo puts back (a move is undone by a move).
func isMovedOutFile(rel string) bool {
	return path.Base(rel) == MovedOutName && path.Base(path.Dir(rel)) == taskfiles.DirName
}

// movedOutPath: the file of the Moved out of owner's space.
func (wk *Wiki) movedOutPath(owner Owner) string {
	return filepath.Join(wk.TaskFiles.Dir(owner), MovedOutName)
}

// readMovedOut: the Moved out kept at path, owner's: none where there is
// no file; taskfiles.ErrCorrupt where it can't be read (an entry without
// tasks, or with an item that is no task, too), so a write refuses rather
// than writing over what it keeps. Keys Zonewiki doesn't know are not
// kept: a write leaves them out.
func (wk *Wiki) readMovedOut(path string, owner Owner) (*movedOut, error) {
	wk.movedOutParses.Add(1)
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &movedOut{}, nil
	}
	var m movedOut
	if err != nil || json.Unmarshal(raw, &m) != nil {
		return nil, taskfiles.ErrCorrupt
	}
	m.Entries = slices.DeleteFunc(m.Entries, func(e *movedEntry) bool { return e == nil })
	for _, e := range m.Entries {
		var items []json.RawMessage
		var ok bool
		// Every item a task: one left out (Parse leaves out what isn't an
		// object) would be written back without it.
		if e.tasks, ok = taskmodel.Parse(e.Tasks); !ok || json.Unmarshal(e.Tasks, &items) != nil || len(items) == 0 || len(e.tasks) != len(items) {
			return nil, taskfiles.ErrCorrupt
		}
		for _, t := range e.tasks {
			t.Owner = owner
		}
	}
	return &m, nil
}

// movedOutCount: what a space's Moved out file lists (Wiki.movedOutCounts):
// how many entries under each list (or why it can't be read), as the file
// was when it was read (its stat: inode, size, time): what a move's check
// asks (mayKeepMovedOut), every time, of a file that may be megabytes. Filled on first need, set by
// every write of Zonewiki's (movedOut.write, under the task files' lock),
// and read again when the file isn't the one it was read from (a hand
// edit); in memory only.
type movedOutCount struct {
	info  os.FileInfo
	lists map[string]int
	err   error
}

// countsOf: how many entries m lists under each list.
func countsOf(m *movedOut) map[string]int {
	out := map[string]int{}
	for _, e := range m.Entries {
		if len(e.tasks) > 0 {
			out[e.List]++
		}
	}
	return out
}

// keepCounts: what the file at path, as info has it, lists (m), or why it
// can't be read (err); none kept where info is nil (no file).
func (wk *Wiki) keepCounts(path string, info os.FileInfo, m *movedOut, err error) {
	wk.movedOutCounts.Lock()
	defer wk.movedOutCounts.Unlock()
	if info == nil {
		delete(wk.movedOutCounts.files, path)
		return
	}
	k := movedOutCount{info: info, err: err}
	if err == nil {
		k.lists = countsOf(m)
	}
	wk.movedOutCounts.files[path] = k
}

// movedOutLists: how many entries the Moved out of owner's space lists
// under each list (movedOutCounts): a look at its file, parsed only when
// it isn't the one last read or written; none without a file;
// taskfiles.ErrCorrupt where it can't be read.
func (wk *Wiki) movedOutLists(owner Owner) (map[string]int, error) {
	path := wk.movedOutPath(owner)
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		wk.keepCounts(path, nil, nil, nil)
		return nil, nil
	}
	if err != nil {
		return nil, taskfiles.ErrCorrupt
	}
	wk.movedOutCounts.Lock()
	k, ok := wk.movedOutCounts.files[path]
	wk.movedOutCounts.Unlock()
	if ok && os.SameFile(k.info, info) && k.info.ModTime().Equal(info.ModTime()) && k.info.Size() == info.Size() {
		return k.lists, k.err
	}
	// The stat before the read: a write between them shows as another
	// file at the next look.
	m, err := wk.readMovedOut(path, owner)
	wk.keepCounts(path, info, m, err)
	if err != nil {
		return nil, err
	}
	return countsOf(m), nil
}

// write: m at path, atomically, in wk; the file goes where nothing is
// kept. What it lists is kept for a move's check (Wiki.movedOutCounts).
func (m *movedOut) write(wk *Wiki, path string) error {
	m.Entries = slices.DeleteFunc(m.Entries, func(e *movedEntry) bool { return len(e.tasks) == 0 })
	if len(m.Entries) == 0 {
		wk.keepCounts(path, nil, nil, nil)
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	for _, e := range m.Entries {
		text, err := taskmodel.Encode(e.tasks)
		if err != nil {
			return err
		}
		e.Tasks = json.RawMessage(text)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return err
	}
	wk.keepCounts(path, nil, nil, nil)
	if err := atomicfile.Write(path, b.String()); err != nil {
		return err
	}
	if info, err := os.Stat(path); err == nil {
		wk.keepCounts(path, info, m, nil)
	}
	return nil
}

// keeps: m has an entry of the task t alone, listed under list, that
// keeps it as t is, without files: alike but for its moves (the "moved"
// lines of its history) and its place in the order, which a move out and
// back changes. (A task with files has an entry each time: their bytes
// may have changed, at the commit each entry reads them at.)
func (m *movedOut) keeps(list string, t *Task) bool {
	bare := func(x *Task) *Task {
		c := x.Clone()
		c.SortOrder = nil
		c.History = slices.DeleteFunc(c.History, func(h taskmodel.HistoryEntry) bool { return h.Event == "moved" })
		return c
	}
	was := bare(t)
	return slices.ContainsFunc(m.Entries, func(e *movedEntry) bool {
		return e.Kind == movedTask && e.List == list && len(e.tasks) == 1 && len(e.Files) == 0 && bare(e.tasks[0]).Same(was)
	})
}

// keepLeft: the Leave of the task store (taskfiles.Store.Leave): each task
// a write of user's takes to another space is kept in the Moved out of the
// space it leaves, as its file has it, an entry of its own; the tasks of a
// list that moves whole one entry, of the list. Nothing a write brings
// into a space takes an entry of it away.
// Written before the write's task files; the paths, for its commit, and
// how to put the files back as they were (Store.Leave).
func (wk *Wiki) keepLeft(user Asker, left []taskfiles.Left) ([]string, func(), error) {
	kept := map[Owner]*movedOut{}
	var order []Owner
	get := func(o Owner) (*movedOut, error) {
		if m, ok := kept[o]; ok {
			return m, nil
		}
		m, err := wk.readMovedOut(wk.movedOutPath(o), o)
		if err != nil {
			return nil, err
		}
		kept[o], order = m, append(order, o)
		return m, nil
	}
	at, base := wk.Timestamp(), ""
	if wk.Cfg.GitEnabled {
		base = wk.headCommit().sha
	}
	wholes := map[string]*movedEntry{}
	for _, l := range left {
		from, err := get(l.From)
		if err != nil {
			return nil, nil, err
		}
		files := wk.taskFilesNow(l.From, l.Was.ID)
		if l.Whole == nil && len(files) == 0 && from.keeps(l.List, l.Was) {
			continue // a move out and back and out again adds nothing
		}
		key := l.From.String() + "\x00" + l.List
		e := wholes[key]
		if e == nil || l.Whole == nil {
			e = &movedEntry{ID: UUID4(), Kind: movedTask, List: l.List, Left: l.List, By: user.Name, At: at,
				To: l.To.String(), ToList: l.ToList, Files: map[string][]string{}, Commit: base}
			if l.Whole != nil {
				e.Kind, e.Settings, e.Owners = movedList, maps.Clone(l.Whole.Settings), l.Whole.Owners()
				wholes[key] = e
			}
			from.Entries = append(from.Entries, e)
		}
		e.tasks = append(e.tasks, l.Was)
		if len(files) > 0 {
			e.Files[l.Was.ID] = files
		}
	}
	return wk.writeMovedOut(order, kept)
}

// writeMovedOut: the Moved out of each owner of order, as kept has it,
// written; the paths, and how to put them back as they were (keepLeft).
// One that fails puts back those written before it.
func (wk *Wiki) writeMovedOut(order []Owner, kept map[Owner]*movedOut) ([]string, func(), error) {
	var paths []string
	was := map[string][]byte{}
	back := func() {
		for _, path := range paths {
			if raw, ok := was[path]; !ok {
				_ = os.Remove(path)
			} else if err := atomicfile.Write(path, string(raw)); err != nil {
				Logf("%s can't be put back: %v", path, err)
			}
		}
	}
	for _, o := range order {
		path := wk.movedOutPath(o)
		if raw, err := os.ReadFile(path); err == nil {
			was[path] = raw
		}
		if err := kept[o].write(wk, path); err != nil {
			back()
			return nil, nil, err
		}
		paths = append(paths, path)
	}
	return paths, back, nil
}

// taskFilesNow: the files of the task id in owner's folder as they lie on
// disk, by their paths in it (slash-separated), A–Z: what the space's
// history holds of them at a move that takes them away.
func (wk *Wiki) taskFilesNow(owner Owner, id string) []string {
	root := filepath.Join(wk.Cfg.Data, filepath.FromSlash(TaskFilesFolder(owner, id)))
	var out []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	slices.Sort(out)
	return out
}

// mayKeepMovedOut: why a write that would take a task or a list out of
// owner's space is refused before anything of it is written, nil where it
// may: the space's Moved out can't be read (taskfiles.ErrCorrupt), and is
// never written over; or it is full (movedOutMost). Without users nothing
// is kept.
func (wk *Wiki) mayKeepMovedOut(owner Owner) error {
	if wk.Settings().Users == nil {
		return nil
	}
	lists, err := wk.movedOutLists(owner)
	n := 0
	for _, c := range lists {
		n += c
	}
	if err == nil && n >= movedOutMost {
		return Refuse(msgMovedOutFull, movedOutMost)
	}
	return err
}

// movedOutRenamed: the list old of owner is to be renamed to name: its
// Moved out with what it lists under old listed under name, for the
// rename to write (read while it plans, before anything is written: one
// that can't be read refuses it); nil when nothing was kept of the list.
func (wk *Wiki) movedOutRenamed(owner Owner, old, name string) (*movedOut, error) {
	m, err := wk.readMovedOut(wk.movedOutPath(owner), owner)
	if err != nil {
		return nil, err
	}
	changed := false
	for _, e := range m.Entries {
		if e.List == old {
			e.List, changed = name, true
		}
	}
	if !changed {
		return nil, nil
	}
	return m, nil
}
