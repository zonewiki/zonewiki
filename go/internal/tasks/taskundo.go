// The undo of task changes from Changes (its Undo, undo_changes): the tasks
// a commit changed, read from the history (TasksOfCommit), what an undo of
// them does (TaskUndoPlan), who may (MayUndoTask) and the tasks put back,
// under the task files' lock (TaskUndoLocked). Content's undo.go has the
// operation, with the pages' half.

package tasks

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// ---- undoing changes of tasks (Changes' Undo, undo_changes) ----

// TasksOfCommit: the tasks the commit v changed in its task files
// (files: the commit's changes of them), each as it was before it and as
// it left it, read from the history (TextAt of the commit and of its
// first parent): only at undo time, never to list Changes. A task that
// only went into another file unchanged (its month's archive) is none of
// them. Read in v's store, the commit's as the caller has it. Refused
// where a text can't be read, or the store can't be opened, never read
// as no tasks; and where v did something to tasks without an id (written
// by hand), or to one an owner had twice, each copy another, as nothing
// tells which of them is which. The refusal names v as a list door shows it
// (Short), and no task.
func (tk *Tasks) TasksOfCommit(v storage.VersionAt, files []history.FileChange) (map[string]*tasklogic.TaskUndo, error) {
	h, err := tk.HistoryIn(v.Store)
	if err != nil {
		return nil, refusal.RefuseAs(refusal.RefusedConflict, msgUndoTaskHistoryUnreadable, v.Short())
	}
	r := &taskUndoTexts{cn: tk, h: h, sha: v.ID}
	before, after := newUndoTasks(), newUndoTasks()
	for _, f := range files {
		if f.Kind != 'A' && !r.read(true, f.Path, before) || f.Kind != 'D' && !r.read(false, f.Path, after) {
			return nil, refusal.RefuseAs(refusal.RefusedConflict, msgUndoTaskHistoryUnreadable, v.Short())
		}
	}
	if !sameTasksInAnyOrder(before.unnamed, after.unnamed) {
		return nil, refusal.RefuseAs(refusal.RefusedConflict, msgUndoTaskUnnamed, v.Short())
	}
	out := map[string]*tasklogic.TaskUndo{}
	for _, side := range []*undoTasks{before, after} {
		for id := range side.byID {
			b, a := before.byID[id], after.byID[id]
			if doubled(b) || doubled(a) {
				if !sameTasksInAnyOrder(b, a) {
					return nil, refusal.RefuseAs(refusal.RefusedConflict, msgUndoTaskDoubled, v.Short())
				}
			} else if to, left := firstTask(b), firstTask(a); !tasklogic.SameTask(left, to) {
				out[id] = &tasklogic.TaskUndo{ID: id, To: to, Left: left}
			}
		}
	}
	return out, nil
}

// undoTasks: the tasks of a change's task files on one side of it, by id,
// in the order read; those without one (only a hand writes them) apart.
type undoTasks struct {
	byID    map[string][]*access.Task
	unnamed []*access.Task
}

// newUndoTasks: none yet.
func newUndoTasks() *undoTasks { return &undoTasks{byID: map[string][]*access.Task{}} }

// firstTask: the first of tasks, nil for none.
func firstTask(tasks []*access.Task) *access.Task {
	if len(tasks) == 0 {
		return nil
	}
	return tasks[0]
}

// doubled: one owner has two of tasks (of one id) that aren't alike.
func doubled(tasks []*access.Task) bool {
	for i, t := range tasks {
		if slices.ContainsFunc(tasks[:i], func(o *access.Task) bool { return o.Owner == t.Owner && !tasklogic.SameTask(o, t) }) {
			return true
		}
	}
	return false
}

// sameTasksInAnyOrder: a and b hold the same tasks (SameTask), each as
// often, whatever their order.
func sameTasksInAnyOrder(a, b []*access.Task) bool {
	if len(a) != len(b) {
		return false
	}
	rest := slices.Clone(b)
	for _, t := range a {
		i := slices.IndexFunc(rest, func(o *access.Task) bool { return tasklogic.SameTask(t, o) })
		if i < 0 {
			return false
		}
		rest = slices.Delete(rest, i, i+1)
	}
	return true
}

// taskUndoTexts: the task files of the change sha as the history has
// them at it and at its first parent (asked once), for TasksOfCommit.
type taskUndoTexts struct {
	cn     *Tasks
	h      storage.History
	sha    storage.Version
	parent storage.Version
}

// text: the file rel as the change left it or, before, as it was before
// it; false where the history can't say.
func (r *taskUndoTexts) text(before bool, rel string) (string, bool) {
	ctx, v := context.Background(), r.sha
	if before {
		if r.parent == "" {
			c, err := r.h.Change(ctx, r.sha)
			if err != nil || len(c.Parents) == 0 {
				return "", false
			}
			r.parent = c.Parents[0]
		}
		v = r.parent
	}
	text, err := r.h.TextAt(ctx, v, rel)
	return text, err == nil
}

// read: the tasks of the task file rel (text), added to into; false where
// the text can't be read or parsed, never read as a file of no tasks.
func (r *taskUndoTexts) read(before bool, rel string, into *undoTasks) bool {
	text, ok := r.text(before, rel)
	if !ok {
		return false
	}
	if strings.TrimSpace(text) == "" {
		return true
	}
	tasks, ok := taskmodel.Parse([]byte(text))
	if !ok {
		return false
	}
	owner, _ := r.cn.TaskFiles.FileOwner(rel)
	for _, t := range tasks {
		t.Owner = owner
		if t.ID == "" {
			into.unnamed = append(into.unnamed, t)
		} else {
			into.byID[t.ID] = append(into.byID[t.ID], t)
		}
	}
	return true
}

// TaskUndoPlan: what undoing the commits versions, of one store or
// several, each store's ordered by its own history (files: each one's
// task files, by its id), does to tasks: each task they changed as it
// was before the first of them that changed it, and as the last of them
// left it; a task changed in two stores is refused, to be undone one
// space at a time. Refused where
// a commit that isn't among them changed one of the tasks in between:
// what a later one found isn't what an earlier one left, and the undo
// would take that along.
func (tk *Tasks) TaskUndoPlan(versions []storage.VersionAt, files map[storage.VersionAt][]history.FileChange) ([]*tasklogic.TaskUndo, error) {
	type step struct {
		sha storage.VersionAt
		u   *tasklogic.TaskUndo
	}
	byTask := map[string][]step{}
	var ids []string
	for _, sha := range versions {
		changed, err := tk.TasksOfCommit(sha, files[sha])
		if err != nil {
			return nil, err
		}
		for id, u := range changed {
			if byTask[id] == nil {
				ids = append(ids, id)
			}
			byTask[id] = append(byTask[id], step{sha, u})
		}
	}
	slices.Sort(ids)
	orders := map[storage.StoreKey]map[storage.VersionAt]int{} // each store's, newest first, read when a task was changed by several of its versions
	var plan []*tasklogic.TaskUndo
	for _, id := range ids {
		steps := byTask[id]
		if len(steps) > 1 {
			key := steps[0].sha.Store
			if slices.ContainsFunc(steps, func(s step) bool { return s.sha.Store != key }) {
				return nil, refusal.RefuseAs(refusal.RefusedConflict, msgUndoTaskTwoSpaces, steps[0].u.Title())
			}
			at, ok := orders[key]
			if !ok {
				var err error
				if at, err = tk.undoOrder(key); err != nil {
					return nil, err
				}
				orders[key] = at
			}
			for _, s := range steps {
				if _, ok := at[s.sha]; !ok {
					return nil, refusal.Refuse(msgUndoTaskTooFarBack, s.sha.Short())
				}
			}
			slices.SortFunc(steps, func(a, b step) int { return cmp.Compare(at[b.sha], at[a.sha]) }) // oldest first
			for i := 1; i < len(steps); i++ {
				if !tasklogic.SameTask(steps[i].u.To, steps[i-1].u.Left) {
					return nil, refusal.RefuseAs(refusal.RefusedConflict, msgUndoTaskChangedBetween, steps[i].u.Title())
				}
			}
		}
		plan = append(plan, &tasklogic.TaskUndo{ID: id, To: steps[0].u.To, Left: steps[len(steps)-1].u.Left})
	}
	return plan, nil
}

// undoOrder: where each of the latest history.UndoWindow versions of the
// store key stands among them, newest first (LatestVersions' order:
// children before their parents); an error where its history couldn't
// give them, never an order of none.
func (tk *Tasks) undoOrder(key storage.StoreKey) (map[storage.VersionAt]int, error) {
	latest, err := tk.LatestVersions(context.Background(), key, history.UndoWindow)
	if err != nil {
		return nil, err
	}
	at := make(map[storage.VersionAt]int, len(latest))
	for i, c := range latest {
		at[c.Version] = i
	}
	return at, nil
}

// taskUndoBackIDs: every owner's ids (IDsLocked, strict) where plan brings
// back a task user has none of now (not in current), so that one there
// again where user doesn't see it is refused; nil where none comes back.
func (tk *Tasks) taskUndoBackIDs(plan []*tasklogic.TaskUndo, current map[string]*access.Task) (map[string]bool, error) {
	for _, u := range plan {
		if current[u.ID] == nil && u.Left == nil {
			return tk.TaskFiles.IDsLocked()
		}
	}
	return nil, nil
}

// undoCurrent: by id, each task of plan as it is now among tasks: of two
// owners' tasks of one id, the one kept where the changes left it.
func undoCurrent(plan []*tasklogic.TaskUndo, tasks []*access.Task) map[string]*access.Task {
	current := map[string]*access.Task{}
	for _, u := range plan {
		for _, t := range tasks {
			if t.ID == u.ID && (current[u.ID] == nil || u.Left != nil && t.Owner == u.Left.Owner) {
				current[u.ID] = t
			}
		}
	}
	return current
}

// TaskUndoLocked: the tasks of plan put back (under TaskFiles.Lock), as
// the write that does it: each that is as the changes left it (Same, and
// kept by the same owner: not changed again since, by anyone), back as it
// was before them, whole, its history too (an undo from Changes is a
// change like any other, in Changes; the task's history reads as it did
// before the change); one that already is as it was, left. Refused, before
// anything is written, where a task was changed again since, or isn't the
// user's to put back (MayUndoTask).
//
//zone:complex 19
func (tk *Tasks) TaskUndoLocked(user access.Asker, plan []*tasklogic.TaskUndo) (*tasklogic.TaskUndoWrite, error) {
	if err := tk.MayWriteTasks(user); err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, u := range plan {
		ids[u.ID] = true
	}
	active, closed, err := tk.TaskFiles.ReadTasksForWriteLocked(user, ids)
	if err != nil {
		return nil, err
	}
	current := undoCurrent(plan, slices.Concat(active, closed))
	every, err := tk.taskUndoBackIDs(plan, current)
	if err != nil {
		return nil, err
	}
	lists := tk.TaskLists(user)
	tw := &tasklogic.TaskUndoWrite{}
	var gone, back []*access.Task // as they are now, and as they are put back
	for _, u := range plan {
		cur := current[u.ID]
		if cur == nil && u.Left == nil && every[strings.ToLower(u.ID)] { // there again, where user doesn't see it
			return nil, refusal.RefuseAs(refusal.RefusedConflict, msgUndoTaskChangedSince, u.Title())
		}
		switch {
		case tasklogic.SameTask(cur, u.To):
			continue // as it was already
		case !tasklogic.SameTask(cur, u.Left) || undoMeetsAnother(u, cur, active, closed):
			return nil, refusal.RefuseAs(refusal.RefusedConflict, msgUndoTaskChangedSince, u.Title())
		}
		if err := tk.MayUndoTask(user, u, cur, lists); err != nil {
			return nil, err
		}
		if cur != nil {
			gone = append(gone, cur)
		}
		if u.To != nil {
			back = append(back, u.To.Clone())
		}
		switch {
		case u.To == nil:
			tw.Gone = append(tw.Gone, u.Title().String())
		case u.Left == nil:
			tw.Returned = append(tw.Returned, u.Title().String())
		default:
			tw.Back = append(tw.Back, u.Title().String())
		}
	}
	tw.Active, tw.Closed = tasklogic.Without(active, gone...), tasklogic.Without(closed, gone...)
	for _, t := range back {
		if t.IsOpen() {
			tw.Active = append(tw.Active, t)
		} else {
			tw.Closed = append(tw.Closed, t)
		}
	}
	return tw, nil
}

// undoMeetsAnother: the undo u would take cur back to an owner who has
// another task of its id by now (among active and closed; one in an archive
// not read is found by the write: taskfiles.ErrIDTaken): that owner's files
// keep one task of an id, so the next write would drop one of the two.
func undoMeetsAnother(u *tasklogic.TaskUndo, cur *access.Task, active, closed []*access.Task) bool {
	return u.To != nil && slices.ContainsFunc(slices.Concat(active, closed), func(t *access.Task) bool {
		return t != cur && t.ID == u.ID && t.Owner == u.To.Owner
	})
}

// MayUndoTask: user may put the task u back where it was, as it was
// (cur: as it is now, as the changes left it): the rules of any write of
// tasks, asked of the place it goes back to and the one it leaves. A task
// the changes made goes as deleting it goes (mayDeleteTask); one goes back
// into its list only while that list is there and is the user's to write
// (CanWriteList), or into its user's own Inbox; a shared task never into
// a private place, and never into another space: a move between spaces
// is asked first (applyList), which an undo can't, so it is made as a
// move. Between one user's own lists (personal and private spaces') it
// goes back: they see it alone either way, and its files go back with it
// where they can (mayCarryTaskFiles).
//
//zone:complex 20
func (tk *Tasks) MayUndoTask(user access.Asker, u *tasklogic.TaskUndo, cur *access.Task, lists map[string]tasksyntax.ListInfo) error {
	if u.To == nil {
		if !tk.MayDeleteTask(user, cur) {
			return refusal.Refuse(msgUndoTaskWouldDelete, u.Title())
		}
		return nil
	}
	to := u.To
	if to.Owner.Personal() && tk.LacksPrivate(user) {
		return tk.PrivateRefused(user)
	}
	if to.List != "" {
		l, ok := lists[tasksyntax.TaskListRef(to, lists)]
		if !ok {
			return tk.undoListGone(user, u)
		}
		if err := tk.MayWriteTasksAt(user, tk.OwnerPlace(l.Owner)); err != nil {
			return err
		}
	} else if !tk.Own(tk.OwnerPlace(to.Owner), user) {
		return refusal.Refuse(msgUndoTaskNoList, u.Title())
	}
	if cur == nil {
		return nil
	}
	if l, ok := lists[tasksyntax.TaskListRef(cur, lists)]; ok && cur.List != "" {
		if err := tk.MayWriteTasksAt(user, tk.OwnerPlace(l.Owner)); err != nil {
			return err
		}
	}
	switch fromPrivate, toPrivate := cur.Owner.Personal(), to.Owner.Personal(); {
	case toPrivate && !fromPrivate:
		return refusal.Refuse(msgUndoTaskUnshare, u.Title())
	case tk.undoCrossesSpaces(cur.Owner, to.Owner):
		return refusal.Refuse(msgUndoTaskOtherSpace, u.Title())
	}
	return tk.mayCarryTaskFiles(cur.ID, cur.Owner, to.Owner, to.List)
}

// undoListGone: what putting the task u back into its list, which user sees
// none of, is refused with: that the list is gone, or ErrCorrupt where that
// can't be told (ListUnread).
func (tk *Tasks) undoListGone(user access.Asker, u *tasklogic.TaskUndo) error {
	if err := tk.ListUnread(user, tasksyntax.ListRef(u.To.Owner, u.To.List)); err != nil {
		return err
	}
	return refusal.RefuseAs(refusal.RefusedConflict, msgUndoTaskListGone, u.Title(), u.To.List)
}

// undoCrossesSpaces: an undo would take a task from the owner from to the
// owner to in another space. Between one user's own lists
// (their personal space's and Inbox, their private spaces'), seen by them
// alone either way, it doesn't.
func (tk *Tasks) undoCrossesSpaces(from, to access.Owner) bool {
	fromUser, _ := from.User()
	toUser, _ := to.User()
	if from.Private() && to.Private() && fromUser == toUser {
		return false
	}
	return tk.OwnerPlace(from) != tk.OwnerPlace(to)
}
