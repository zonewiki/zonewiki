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
	"strings"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// MovedOutName: the file of a space's Moved out, in its _tasks/.
const MovedOutName = "movedout.json"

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
// (To, an owner as text, and ToList), a list's settings, and its tasks as
// their files had them. Restore: the id each task (by its id) gets when it
// is restored, chosen at the move, so a restore cut off by a kill and done
// again makes no second copy. Files: each task's files then, by their
// paths in its folder of _tasks/files/, which the space's history holds.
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
	Restore  map[string]string   `json:"restore"`
	Files    map[string][]string `json:"files,omitempty"`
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
// no file; taskfiles.ErrCorrupt where it can't be read, so a write refuses
// rather than writing over what it keeps.
func readMovedOut(path string, owner Owner) (*movedOut, error) {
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
		var ok bool
		if e.tasks, ok = taskmodel.Parse(e.Tasks); !ok {
			return nil, taskfiles.ErrCorrupt
		}
		for _, t := range e.tasks {
			t.Owner = owner
		}
	}
	return &m, nil
}

// write: m at path, atomically; the file goes where nothing is kept.
func (m *movedOut) write(path string) error {
	m.Entries = slices.DeleteFunc(m.Entries, func(e *movedEntry) bool { return len(e.tasks) == 0 })
	if len(m.Entries) == 0 {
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
	return atomicfile.Write(path, b.String())
}

// drop: the task id (as it was in the space, or as a restore makes it)
// is in the space again: what is kept of it goes, and an entry left
// without a task with it. True when something went.
func (m *movedOut) drop(ids map[string]bool) bool {
	gone := false
	for _, e := range m.Entries {
		n := len(e.tasks)
		e.tasks = slices.DeleteFunc(e.tasks, func(t *Task) bool {
			return ids[strings.ToLower(t.ID)] || ids[strings.ToLower(e.Restore[t.ID])]
		})
		if len(e.tasks) < n {
			gone = true
			for id := range e.Restore {
				if !slices.ContainsFunc(e.tasks, func(t *Task) bool { return t.ID == id }) {
					delete(e.Restore, id)
					delete(e.Files, id)
				}
			}
		}
	}
	m.Entries = slices.DeleteFunc(m.Entries, func(e *movedEntry) bool { return len(e.tasks) == 0 })
	return gone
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
// list that moves whole one entry, of the list. A task that comes back
// into a space by a move takes what that space kept of it away. Written
// before the write's task files; the paths, for its commit.
func (wk *Wiki) keepLeft(user Asker, left []taskfiles.Left) ([]string, error) {
	kept := map[Owner]*movedOut{}
	var order []Owner
	get := func(o Owner) (*movedOut, error) {
		if m, ok := kept[o]; ok {
			return m, nil
		}
		m, err := readMovedOut(wk.movedOutPath(o), o)
		if err != nil {
			return nil, err
		}
		kept[o], order = m, append(order, o)
		return m, nil
	}
	at := wk.Timestamp()
	wholes := map[string]*movedEntry{}
	for _, l := range left {
		to, err := get(l.To)
		if err != nil {
			return nil, err
		}
		to.drop(map[string]bool{strings.ToLower(l.Was.ID): true})
		from, err := get(l.From)
		if err != nil {
			return nil, err
		}
		key := l.From.String() + "\x00" + l.List
		e := wholes[key]
		if e == nil || l.Whole == nil {
			e = &movedEntry{ID: UUID4(), Kind: movedTask, List: l.List, Left: l.List, By: user.Name, At: at,
				To: l.To.String(), ToList: l.ToList, Restore: map[string]string{}, Files: map[string][]string{}}
			if l.Whole != nil {
				e.Kind, e.Settings = movedList, maps.Clone(l.Whole.Settings)
				wholes[key] = e
			}
			from.Entries = append(from.Entries, e)
		}
		e.tasks = append(e.tasks, l.Was)
		e.Restore[l.Was.ID] = UUID4()
		if files := wk.taskFilesNow(l.From, l.Was.ID); len(files) > 0 {
			e.Files[l.Was.ID] = files
		}
	}
	var paths []string
	for _, o := range order {
		path := wk.movedOutPath(o)
		if err := kept[o].write(path); err != nil {
			return paths, err
		}
		paths = append(paths, path)
	}
	return paths, nil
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
	owner, name, err := wk.movedOutAt(user, ref)
	if err != nil {
		return nil, err
	}
	m, err := readMovedOut(wk.movedOutPath(owner), owner)
	if err != nil {
		return nil, err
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
	return out, nil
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
	m, err := readMovedOut(wk.movedOutPath(owner), owner)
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
// space as tasks of their own, each under the id the entry chose for it
// (the task that moved keeps its id where it went, and the two go on
// apart), its text's links to its files following it, its files copied
// back from the space's history (restoreTaskFiles), the open ones on top
// of the order. A task goes into the list it is listed under; where none
// has that name now, a list that moved whole is made again with its
// settings, as user's list, and a task's goes to its space's general (a
// personal space's to the Inbox). One commit; the entry leaves Moved out
// once the tasks are written (WriteBothThen). Returns the tasks restored.
func (wk *Wiki) RestoreMovedOut(user Asker, ref, id, suffix string) ([]*Task, error) {
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	owner, m, e, err := wk.movedOutFor(user, ref, id)
	if err != nil {
		return nil, err
	}
	active, closed, err := wk.TaskFiles.ReadForWriteLocked(user)
	if err != nil {
		return nil, err
	}
	list, also, err := wk.movedOutTarget(user, owner, e)
	if err != nil {
		return nil, err
	}
	existing := wk.TaskFiles.IDsLocked()
	var restored, opened []*Task
	for _, t := range e.tasks {
		newID := e.Restore[t.ID]
		if !UUID4RE.MatchString(newID) || existing[strings.ToLower(newID)] {
			continue // restored already (a restore cut off), or no id to give it
		}
		old := t.Clone()
		t.ID, t.Owner, t.List, t.SortOrder = newID, owner, list, nil
		relinkTaskFiles(t, old.ID)
		also = append(also, wk.restoreTaskFiles(user, owner, old.ID, newID, e.Files[old.ID])...)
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
		return []string{path}, m.write(path)
	}
	msg := "Restore a task moved out of #" + e.List
	if e.Kind == movedList {
		msg = "Restore the list #" + e.Left + " moved out of its space"
	}
	return restored, wk.TaskFiles.WriteBothThen(user, active, closed, msg+suffix, then, NonEmpty(also)...)
}

// movedOutTarget: the list the tasks of the entry e of owner's Moved out
// go to when user restores it, and the registry's path where it had to be
// written for it: the list it is listed under where owner has one of that
// name; else, of a list that moved whole, that list made again (its
// settings, user its owner, as a list they make); of a task, the space's
// general, made when there is none (EnsureGeneralLocked), a personal
// space's Inbox.
func (wk *Wiki) movedOutTarget(user Asker, owner Owner, e *movedEntry) (string, []string, error) {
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
			l.SetOwners([]string{user.Name})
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
// folder of the task restored as id: each as the commit before the one
// that took the folder away had it (the move's commit, or the start's
// that ended a carry cut off), read through the doors to that history
// (CanSeeInHistoryAt, which asks seesTaskFilesPast, and gitBlob). A file
// the history doesn't hold (a wiki without git, a move not committed) is
// said in the log and left out. The paths written, for the commit.
func (wk *Wiki) restoreTaskFiles(user Asker, owner Owner, old, id string, files []string) []string {
	if len(files) == 0 || !wk.Cfg.GitEnabled {
		return nil
	}
	folder := TaskFilesFolder(owner, old)
	r := wk.RunGit("rev-list", "-1", "HEAD", "--", folder)
	gone := strings.TrimSpace(r.Stdout)
	if r.Code != 0 || gone == "" {
		Logf("the files of the task %s aren't in the history of %s/: restored without them", old, folder)
		return nil
	}
	var paths []string
	for _, f := range files {
		rel := folder + "/" + f
		if !filepath.IsLocal(filepath.FromSlash(f)) || !wk.CanSeeInHistoryAt(user, rel, gone+"^") {
			continue
		}
		b, ok := wk.gitBlob(gone+"^", rel)
		if !ok {
			Logf("the file %s isn't in the history before %s: the task restored as %s is without it", rel, gone, id)
			continue
		}
		dest := filepath.Join(wk.Cfg.Data, filepath.FromSlash(TaskFilesFolder(owner, id)), filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			Logf("%s: %v", dest, err)
			continue
		}
		if err := atomicfile.Write(dest, string(b)); err != nil {
			Logf("%s: %v", dest, err)
			continue
		}
		paths = append(paths, dest)
	}
	return paths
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
	if err := m.write(path); err != nil {
		return err
	}
	_, err = wk.TaskFiles.CommitFiles(user, "Remove from Moved out of #"+e.List+suffix, []string{path})
	return err
}

// movedOutRenamed: the list old of owner is renamed to name: what its
// Moved out lists is listed under the new name; the file's path when it
// was written (under the task files' lock, in the rename's commit), ""
// when nothing was kept of the list.
func (wk *Wiki) movedOutRenamed(owner Owner, old, name string) (string, error) {
	path := wk.movedOutPath(owner)
	m, err := readMovedOut(path, owner)
	if err != nil {
		return "", err
	}
	changed := false
	for _, e := range m.Entries {
		if e.List == old {
			e.List, changed = name, true
		}
	}
	if !changed {
		return "", nil
	}
	return path, m.write(path)
}

// MendMovedOut: at start, what a space's Moved out keeps of a task that
// is in that space (a move cut off by a kill after what was kept was
// written, before the task left) or of one restored already (a restore
// cut off before its entry went) goes; all in one commit by Zonewiki.
func (wk *Wiki) MendMovedOut() {
	if wk.Settings().Users == nil {
		return
	}
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	ids := map[Owner]map[string]bool{}
	every := wk.TaskFiles.EveryLocked()
	var paths []string
	for _, o := range wk.TaskFiles.EveryOwner() {
		path := wk.movedOutPath(o)
		if !Exists(path) {
			continue
		}
		m, err := readMovedOut(path, o)
		if err != nil {
			Logf("%s can't be read: %v", path, err)
			continue
		}
		if ids[o] == nil {
			ids[o] = map[string]bool{}
			for _, t := range every {
				if t.Owner == o {
					ids[o][strings.ToLower(t.ID)] = true
				}
			}
		}
		if !m.drop(ids[o]) {
			continue
		}
		wk.TaskFiles.Hold()
		if err := m.write(path); err != nil {
			Logf("%s: %v", path, err)
			continue
		}
		Logf("%s kept tasks that are in their space: taken out", path)
		paths = append(paths, path)
	}
	wk.TaskFiles.Release()
	if len(paths) > 0 {
		if err := wk.GitCommit("", "Take from Moved out what is in its space", paths...); err != nil {
			Logf("Moved out can't be committed: %v", err)
		}
	}
}

// MovedOutShown: the address (where there is no page) of the list ref,
// read on page ("": none, a plain name is the main space's), where its
// Moved out has an entry user sees: what the Tasks page and an embed show
// a Moved out section for; "" where it has none, or user doesn't see the
// space (MovedOut's rule), and without users, where nothing moves.
func (wk *Wiki) MovedOutShown(user Asker, ref, page string) string {
	if wk.Settings().Users == nil || ref == "" {
		return ""
	}
	if page != "" && !IsInbox(ref, wk.TaskLists(user)) {
		ref = ListRefIn(ref, wk.listsHome(page))
	}
	if entries, err := wk.MovedOut(user, ref); err != nil || len(entries) == 0 {
		return ""
	}
	return ref
}
