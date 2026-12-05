// What the space a task or a list left keeps of it (docs/spec/tasks.md,
// Moved out), as the space a page left keeps it in Deleted Pages: a task
// moved to a list of another space stays with the space it left, as it
// was at the move (its fields, comments and history; its files in that
// space's history), listed under Moved out of the list it left, for that
// space's members; anyone who writes there restores it, as a task of its
// own beside the one that moved. A list that moves whole (Who sees…, Make
// shared…, Delete… into another space) is one entry, restored whole.
//
// Kept in the space's _tasks/movedout.json (MovedOutName), written by the
// move's write before its first task file (taskfiles.Store.Leave), so a
// kill never leaves a task gone with nothing kept, and in its commit; a
// list nothing ever left has no such file, and a view of a list reads it
// alone, never the history. Nothing of the task after the move is ever
// written there.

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
	"strconv"
	"strings"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// MovedOutName: the file of a space's Moved out, in its _tasks/.
const MovedOutName = "movedout.json"

// movedOutMost: the most entries a space's Moved out keeps (a list moved
// whole is one); a move out of a space whose Moved out has as many is
// refused until an owner of the space removes some, none dropped for it.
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
// out, which no undo puts back (a move or a restore is undone by a move
// or a restore).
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
// was when it was read (its stat: inode, size, time): what a view of a
// list asks (MovedOutShown) and a move's check (mayKeepMovedOut), every
// time, of a file that may be megabytes. Filled on first need, set by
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
// kept. What it lists is kept for the views (Wiki.movedOutCounts).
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

// find: the entry id listed under the list name; nil for none.
func (m *movedOut) find(id, name string) *movedEntry {
	for _, e := range m.Entries {
		if e.ID == id && e.List == name {
			return e
		}
	}
	return nil
}

// keepLeft: the Leave of the task store (taskfiles.Store.Leave): each task
// a write of user's takes to another space is kept in the Moved out of the
// space it leaves, as its file has it, an entry of its own; the tasks of a
// list that moves whole one entry, of the list. Nothing a write brings
// into a space takes an entry of it away: only a restore and Remove do.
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

// MovedOutEntry: an entry of a list's Moved out as an asker reads it: its
// id, kind, the list it is listed under, what moved (a task's title, a
// list's name), the line that says it in Zonewiki's words, naming where
// it went only to who sees that space (To, that list's address, "" for
// anyone else), who moved it and when, its tasks as they were then, and
// whether the asker may restore it and take it out of Moved out.
type MovedOutEntry struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	List       string    `json:"list"`
	Title      string    `json:"title"`
	Line       string    `json:"line"`
	To         string    `json:"to,omitempty"`
	By         string    `json:"by"`
	At         string    `json:"at"`
	Tasks      []APITask `json:"tasks"`
	CanRestore bool      `json:"can_restore"`
	CanRemove  bool      `json:"can_remove"`
}

// movedOutAt: the space and the list name ref names, for Moved out: a
// list's address as the Tasks page reads it (no page: a plain name is the
// main space's), "inbox" the asker's Inbox; whether or not a list has the
// name now (a list moved whole, or deleted, has none). A space user doesn't
// see the tasks of, one there isn't and an address that names none answer
// alike: as a list there is none of (MsgNoList).
func (wk *Wiki) movedOutAt(user Asker, ref string) (Owner, string, error) {
	lists := wk.TaskLists(user)
	own := wk.InboxOwner(user)
	owner, name, ok := addressedList(ref, taskmodel.SharedOwner, own)
	if IsInbox(ref, lists) {
		owner, name, ok = own, "", true
	}
	if !ok || !wk.CanSeeList(user, ListInfo{Owner: owner, Name: name}) {
		return owner, "", Refuse(MsgNoList, CleanList(ref))
	}
	return owner, name, nil
}

// MovedOut: the Moved out of the list user names ref (movedOutAt), the
// latest first.
func (wk *Wiki) MovedOut(user Asker, ref string) ([]MovedOutEntry, error) {
	entries, _, err := wk.MovedOutRemovable(user, ref)
	return entries, err
}

// MovedOutRemovable: MovedOut, and how many entries of the whole space's
// Moved out (of every list) user may remove (mayRemoveMoved): what
// Remove all I may takes out (RemoveAllMovedOut).
func (wk *Wiki) MovedOutRemovable(user Asker, ref string) ([]MovedOutEntry, int, error) {
	owner, name, err := wk.movedOutAt(user, ref)
	if err != nil {
		return nil, 0, err
	}
	m, err := wk.readMovedOut(wk.movedOutPath(owner), owner)
	if err != nil {
		return nil, 0, err
	}
	removable := 0
	for _, e := range m.Entries {
		if wk.mayRemoveMoved(user, owner, e) {
			removable++
		}
	}
	writes := wk.MayWriteTasksAt(user, wk.OwnerPlace(owner)) == nil
	out := []MovedOutEntry{}
	for _, e := range slices.Backward(m.Entries) {
		if e.List != name || len(e.tasks) == 0 {
			continue
		}
		v := MovedOutEntry{ID: e.ID, Kind: e.Kind, List: ListRef(owner, e.List), By: e.By, At: e.At,
			Tasks: wk.APITasks(e.tasks), CanRestore: writes, CanRemove: wk.mayRemoveMoved(user, owner, e)}
		what := msgQuoted.With(e.tasks[0].Title)
		v.Title = e.tasks[0].Title
		if e.Kind == movedList {
			what, v.Title = msgListQuoted.With(e.Left), e.Left
		}
		to := taskmodel.ParseOwner(e.To)
		if wk.CanSeeList(user, ListInfo{Owner: to, Name: e.ToList}) {
			v.To = ListRef(to, e.ToList)
			v.Line = msgMovedTo.With(e.By, what, v.To).String()
		} else {
			v.Line = msgMovedOutOf.With(e.By, what).String()
		}
		out = append(out, v)
	}
	return out, removable, nil
}

// mayRemoveMoved: user may take the entry e out of the Moved out of
// owner's space for good: its space's owners, and who made the task, for
// a task that moved alone, as either deletes a task for good
// (mayDeleteTask).
func (wk *Wiki) mayRemoveMoved(user Asker, owner Owner, e *movedEntry) bool {
	p := wk.OwnerPlace(owner)
	if wk.OwnsTasksAt(user, p) {
		return true
	}
	return e.Kind == movedTask && len(e.tasks) == 1 && e.tasks[0].CreatedBy == user.Name && wk.MayWriteTasksAt(user, p) == nil
}

// movedOutFor: under the task files' lock, the Moved out of the list user
// names ref and its entry id, for a write of user's there: refused as a
// list there is none of where they don't see its space (movedOutAt),
// read-only where they only read there, and where no entry has that id
// (one restored or taken out since).
func (wk *Wiki) movedOutFor(user Asker, ref, id string) (Owner, *movedOut, *movedEntry, error) {
	owner, name, err := wk.movedOutAt(user, ref)
	if err != nil {
		return owner, nil, nil, err
	}
	if err := wk.MayWriteTasksAt(user, wk.OwnerPlace(owner)); err != nil {
		return owner, nil, nil, err
	}
	m, err := wk.readMovedOut(wk.movedOutPath(owner), owner)
	if err != nil {
		return owner, nil, nil, err
	}
	e := m.find(id, name)
	if e == nil {
		return owner, nil, nil, RefuseAs(RefusedNotFound, msgMovedOutNone, CleanList(ref))
	}
	return owner, m, e, nil
}

// RestoreMovedOut: user restores the entry id of the Moved out of the
// list ref: its tasks, as they were when they left, come back into the
// space as tasks of their own, each under a new id (the task that moved
// keeps its id where it went, and the two go on apart), its maker kept,
// its text's links to its files following it, its files copied
// back from the space's history (restoreTaskFiles), the open ones on top
// of the order. A task goes into the list it is listed under; where none
// has that name now, a list that moved whole is made again with its
// settings and owners, and a task's goes to its space's general (a
// personal space's to the Inbox). One commit; the entry leaves Moved out
// once the tasks are written (WriteBothThen), so a kill between them leaves
// it beside them, and a restore of it again makes a second copy, never
// none. Returns the tasks restored.
func (wk *Wiki) RestoreMovedOut(user Asker, ref, id, suffix string) (restored []*Task, missing []string, err error) {
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	owner, m, e, err := wk.movedOutFor(user, ref, id)
	if err != nil {
		return nil, nil, err
	}
	active, closed, err := wk.TaskFiles.ReadForWriteLocked(user)
	if err != nil {
		return nil, nil, err
	}
	list, also, err := wk.movedOutTarget(owner, e)
	if err != nil {
		return nil, nil, err
	}
	var opened []*Task
	for _, t := range e.tasks {
		newID, old := UUID4(), t.Clone()
		t.ID, t.Owner, t.List, t.SortOrder = newID, owner, list, nil
		relinkTaskFiles(t, old.ID)
		copied, lost := wk.restoreTaskFiles(user, owner, old.ID, newID, e.Files[old.ID], e.Commit)
		also = append(also, copied...)
		for _, f := range lost {
			missing = append(missing, "“"+t.Title+"”: "+f)
		}
		if t.IsOpen() {
			active, opened = append(active, t), append(opened, t)
		} else {
			closed = append(closed, t)
		}
		restored = append(restored, t)
	}
	PutOnTop(active, opened)
	path := wk.movedOutPath(owner)
	then := func() ([]string, error) {
		m.Entries = slices.DeleteFunc(m.Entries, func(x *movedEntry) bool { return x == e })
		return []string{path}, m.write(wk, path)
	}
	msg := "Restore a task moved out of #" + e.List
	if e.Kind == movedList {
		msg = "Restore the list #" + e.Left + " moved out of its space"
	}
	return restored, missing, wk.TaskFiles.WriteBothThen(user, active, closed, msg+suffix, then, NonEmpty(also)...)
}

// MovedOutMissing: what a restore tells who restored it of the files that
// didn't come back (RestoreMovedOut's missing); "" for none.
func MovedOutMissing(missing []string) string {
	if len(missing) == 0 {
		return ""
	}
	return msgMovedOutFilesMissing.With(strings.Join(missing, ", ")).String()
}

// movedOutTarget: the list the tasks of the entry e of owner's Moved out
// go to when it is restored, and the registry's path where it had to be
// written for it: the list it is listed under where owner has one of that
// name; else, of a list that moved whole, that list made again (its
// settings, the owners it had, the space's owners managing it where none
// of them is there now, as any list's); of a task, the space's
// general, made when there is none (EnsureGeneralLocked), a personal
// space's Inbox.
func (wk *Wiki) movedOutTarget(owner Owner, e *movedEntry) (string, []string, error) {
	reg, err := wk.TaskFiles.ReadListsStrict(owner)
	if err != nil {
		return "", nil, err
	}
	_, refused := checkListName(e.List)
	switch {
	case reg.Find(e.List) != nil:
		return e.List, nil, nil
	case e.Kind == movedList && refused == nil:
		l := &taskfiles.List{Name: e.List, Settings: e.Settings, Owner: owner}
		if l.Settings == nil {
			l.Settings = map[string]string{}
		}
		if !owner.Personal() {
			l.SetOwners(e.Owners)
		}
		reg.Lists = append(reg.Lists, l)
		paths, err := wk.TaskFiles.WriteListsOf(owner, reg)
		return e.List, paths, err
	}
	if _, ok := wk.GeneralFor(owner); !ok {
		return "", nil, nil
	}
	path, err := wk.EnsureGeneralLocked(owner)
	return GeneralListName, []string{path}, err
}

// relinkTaskFiles: the restored task t's text (its description, its
// comments) links its own files by its new id, not by old's, which are
// the files of the task that moved (a task's files are linked as
// /_tasks/files/<id>/…, found by their task wherever it is).
func relinkTaskFiles(t *Task, old string) {
	from, to := "/"+TaskFilesDir+"/"+old+"/", "/"+TaskFilesDir+"/"+t.ID+"/"
	t.Description = strings.ReplaceAll(t.Description, from, to)
	for i := range t.Comments {
		t.Comments[i].Text = strings.ReplaceAll(t.Comments[i].Text, from, to)
	}
}

// restoreTaskFiles: the files (paths in its folder) the task old had in
// owner's space when it left, copied from the space's history into the
// folder of the task restored as id, each as the commit at, the one the
// move was written on, had it, read through the doors to that history
// (CanSeeInHistoryAt, which asks seesTaskFilesPast, and gitBlob). The paths
// written, for the commit, and those that didn't come back (a wiki without
// git, a file that wasn't committed then), for who restores it.
func (wk *Wiki) restoreTaskFiles(user Asker, owner Owner, old, id string, files []string, at string) (written, missing []string) {
	folder := TaskFilesFolder(owner, old)
	for _, f := range files {
		rel := folder + "/" + f
		var b []byte
		ok := wk.Cfg.GitEnabled && at != "" && filepath.IsLocal(filepath.FromSlash(f)) && wk.CanSeeInHistoryAt(user, rel, at)
		if ok {
			b, ok = wk.gitBlob(at, rel)
		}
		dest := filepath.Join(wk.Cfg.Data, filepath.FromSlash(TaskFilesFolder(owner, id)), filepath.FromSlash(f))
		if ok {
			err := os.MkdirAll(filepath.Dir(dest), 0o755)
			if err == nil {
				err = atomicfile.Write(dest, string(b))
			}
			ok = err == nil
		}
		if !ok {
			Logf("the file %s isn't restored with the task %s: not in the history at %q", rel, id, at)
			missing = append(missing, f)
			continue
		}
		written = append(written, dest)
	}
	return written, missing
}

// RemoveMovedOut: user takes the entry id out of the Moved out of the
// list ref for good (mayRemoveMoved: its space's owners, who made a task
// that moved alone), in a commit of its own; the space's history keeps
// it.
func (wk *Wiki) RemoveMovedOut(user Asker, ref, id, suffix string) error {
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	owner, m, e, err := wk.movedOutFor(user, ref, id)
	if err != nil {
		return err
	}
	if !wk.mayRemoveMoved(user, owner, e) {
		return RefuseAs(RefusedReadOnly, msgMovedOutNotYours)
	}
	m.Entries = slices.DeleteFunc(m.Entries, func(x *movedEntry) bool { return x == e })
	path := wk.movedOutPath(owner)
	wk.TaskFiles.Hold()
	if err := m.write(wk, path); err != nil {
		return err
	}
	_, err = wk.TaskFiles.CommitFiles(user, "Remove from Moved out of #"+e.List+suffix, []string{path})
	return err
}

// RemoveAllMovedOut: user takes every entry of the Moved out of the space
// of the list ref, of every list, that they may (mayRemoveMoved) out for
// good, in one write and one commit, as an owner clears a full one; how
// many. Refused as RemoveMovedOut refuses one: as a list there is none of
// where they don't see the space, read-only where they only read, as an
// entry restored or taken out since where none is left, and as one not
// theirs where they may remove none.
func (wk *Wiki) RemoveAllMovedOut(user Asker, ref, suffix string) (int, error) {
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	owner, _, err := wk.movedOutAt(user, ref)
	if err != nil {
		return 0, err
	}
	if err := wk.MayWriteTasksAt(user, wk.OwnerPlace(owner)); err != nil {
		return 0, err
	}
	path := wk.movedOutPath(owner)
	m, err := wk.readMovedOut(path, owner)
	if err != nil {
		return 0, err
	}
	if len(m.Entries) == 0 {
		return 0, RefuseAs(RefusedNotFound, msgMovedOutNone, CleanList(ref))
	}
	was := len(m.Entries)
	m.Entries = slices.DeleteFunc(m.Entries, func(e *movedEntry) bool { return wk.mayRemoveMoved(user, owner, e) })
	n := was - len(m.Entries)
	if n == 0 {
		return 0, RefuseAs(RefusedReadOnly, msgMovedOutNotYours)
	}
	wk.TaskFiles.Hold()
	if err := m.write(wk, path); err != nil {
		return 0, err
	}
	what := "an entry"
	if n > 1 {
		what = strconv.Itoa(n) + " entries"
	}
	_, err = wk.TaskFiles.CommitFiles(user, "Remove "+what+" from Moved out of the space of #"+CleanList(ref)+suffix, []string{path})
	return n, err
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

// MovedOutShown: the address (where there is no page) of the list ref,
// read on page ("": none, a plain name is the main space's), where its
// Moved out has an entry: what the Tasks page and an embed show a Moved
// out section for; "" where it has none, or user doesn't see the space
// (MovedOut's rule), and without users, where nothing moves.
func (wk *Wiki) MovedOutShown(user Asker, ref, page string) string {
	if wk.Settings().Users == nil || ref == "" {
		return ""
	}
	if page != "" && !IsInbox(ref, wk.TaskLists(user)) {
		ref = ListRefIn(ref, wk.listsHome(page))
	}
	owner, name, err := wk.movedOutAt(user, ref)
	if err != nil {
		return ""
	}
	// What the file lists, kept while it is that file: a view of a list
	// costs a look at it, not a parse (movedOutLists).
	if lists, err := wk.movedOutLists(owner); err != nil || lists[name] == 0 {
		return ""
	}
	return ref
}
