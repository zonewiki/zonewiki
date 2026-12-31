// Many tasks in one write and one commit: tagging, changing and completing
// them, and moving them in the manual order.

package tasks

import (
	"slices"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// TagTasks adds the tags add to the tasks ids and takes remove off them
// (case ignored; a tag a task has keeps its spelling, unless add and remove
// name it in two: tasksyntax.Retag), open and closed, in one commit; the
// batch-tag route and the MCP tools share it. Of two owners' tasks of one id
// the first user may write, or each copy named (FirstOfIDs). Returns the tasks, without
// those no longer there, and on how many of them the tags changed; undos (nil:
// nobody asks) is told what changed of each.
func (tk *Tasks) TagTasks(user access.Asker, ids, add, remove []string, message commitwords.Subject, undos tasklogic.Undos) (updated []*access.Task, changed int, err error) {
	set := tasklogic.RefSet(ids)
	addTags, removeTags := taskmodel.CleanTags(add), taskmodel.CleanTags(remove)
	if len(set) == 0 || len(addTags) == 0 && len(removeTags) == 0 {
		return nil, 0, refusal.Refuse(msgTaskTagsMissing)
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	active, closed, err := tk.TaskFiles.ReadTasksForWriteLocked(user, set)
	if err != nil {
		return nil, 0, err
	}
	updated = []*access.Task{}
	for _, t := range tasklogic.FirstOfIDs(slices.Concat(active, closed), set, func(t *access.Task) bool { return tk.mayChangeTask(user, t) }) {
		tags := tasksyntax.Retag(t.Tags, addTags, removeTags)
		if !slices.Equal(tags, t.Tags) {
			changed++
		}
		old := t.Clone()
		t.Tags = tags
		undos.Note(old, t, nil, nil)
		updated = append(updated, t)
	}
	return updated, changed, tk.TaskFiles.WriteBothLocked(user, active, closed, message)
}

// ChangeTasks changes fields of several tasks in one commit by user: each
// of changes is {id, …fields as UpdateTask takes them}, each task once (a
// second entry would ride beside a move to another space, checked against
// the space entered: the move is a write of its own). A status, a position
// and a look (seen) are refused, an id no longer there skipped, and of two owners' tasks of one id the
// first changed, or the copy named, as by one task's update. Each task's fields are changed as
// one's are (changeTaskFields); one refused refuses all, and refused is its
// id, so that a move to another space, which asks first task by task
// (shared.AskError), says which task asks. Returns the tasks as written;
// who they were given to and who they name are told, all at once. undos (nil:
// nobody asks) is told what changed of each.
func (tk *Tasks) ChangeTasks(user access.Asker, changes []jsonobj.Obj, undos tasklogic.Undos) (updated []*access.Task, refused string, err error) {
	named, err := changesNamed(changes)
	if err != nil {
		return nil, "", err
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	active, closed, err := tk.TaskFiles.ReadTasksForWriteLocked(user, named)
	if err != nil {
		return nil, "", err
	}
	byRef := tasklogic.ByRef(slices.Concat(active, closed))
	updated = []*access.Task{}
	var own Own // kept in the user's own files once all are written
	var writes []TaskWrite
	space := map[*access.Task]access.Owner{} // where each was
	for _, change := range changes {
		id, _ := jsonobj.As[string](change["id"])
		t := byRef(id)
		if t == nil {
			continue
		}
		if slices.Contains(updated, t) { // by its id and as a copy
			return nil, "", refusal.Refuse(msgTaskBatchTwice)
		}
		space[t] = t.Owner
		before, old := AssignedBefore{t.ID: t.Assignee}, t.Clone()
		change, kept, err := tk.takenBack(user, t, change)
		if err != nil {
			return nil, id, err
		}
		who, keep, err := tk.changeTaskFields(user, t, change)
		if err != nil {
			return nil, id, err
		}
		tk.sentBack(user, t, change)
		undos.Note(old, t, change, kept)
		updated, own = append(updated, t), append(own, keep...)
		writes = append(writes, TaskWrite{By: user.Name, Task: t, Before: before, Named: who})
	}
	if len(updated) == 0 {
		return updated, "", nil
	}
	placeArrived(active, updated, space)
	msg := commitwords.TasksUpdated.Say()
	if slices.ContainsFunc(updated, func(t *access.Task) bool { return tk.otherSpace(space[t], t.Owner) }) {
		msg = tasklogic.MovedMessage(msg, true)
	}
	writeErr := tk.TaskFiles.WriteBothLocked(user, active, closed, msg)
	if !saved(writeErr) {
		return nil, "", writeErr
	}
	err = own.KeepAfter(writeErr) // the tasks are written, and told, all the same
	tk.tellTaskWritten(writes...)
	if writeErr != nil {
		return nil, "", err
	}
	return updated, "", err
}

// changesNamed: the ids of the tasks changes name (ChangeTasks), refused
// where one asks for what only one task's update takes (a status, a
// position, a look) or two name one task.
func changesNamed(changes []jsonobj.Obj) (taskmodel.TaskRefs, error) {
	for _, c := range changes {
		if c.Has("completed") || c.Has("wont_do") || c.Has("skip") {
			return nil, refusal.Refuse(msgTaskBatchNoStatus)
		}
		if c.Has("position") || c.Has("seen") {
			return nil, refusal.Refuse(msgTaskBatchOneOnly)
		}
	}
	named := taskmodel.TaskRefs{}
	for _, c := range changes {
		id, _ := jsonobj.As[string](c["id"])
		ref := place.ParseTaskRef(id)
		if named[ref] {
			return nil, refusal.Refuse(msgTaskBatchTwice)
		}
		named[ref] = true
	}
	return named, nil
}

// CompleteTasks gives the tasks ids the status st, done, won't do or open,
// in one commit by user, as one task's update does (moveStatus). Of two
// owners' tasks of one id the first user may write, or each copy named; one that is closed (or
// for open, open) already, or gone, is left out. data: the request, whose
// takes_back says which closings an undo reopens; one closed anew since
// stays closed (tasklogic.ToReopen). Returns the tasks as written, keep
// tasks done first, then those an undo leaves closed; undos (nil: nobody asks)
// is told what changed of each. No one else is told.
func (tk *Tasks) CompleteTasks(user access.Asker, ids []string, st tasklogic.Status, data jsonobj.Obj, undos tasklogic.Undos) ([]*access.Task, error) {
	set := tasklogic.RefSet(ids)
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	active, closed, err := tk.TaskFiles.ReadTasksForWriteLocked(user, set)
	if err != nil {
		return nil, err
	}
	may := func(t *access.Task) bool { return tk.mayChangeTask(user, t) }
	var moving, left []*access.Task
	if st == tasklogic.StatusOpen {
		moving, left = tasklogic.ToReopen(closed, set, data, user.Name, may)
	} else {
		moving = tasklogic.FirstOfIDs(tasklogic.SelectTasks(active, (*access.Task).IsOpen), set, may)
	}
	if st == tasklogic.StatusDone {
		kept := tasklogic.SelectTasks(moving, func(t *access.Task) bool { return t.Keep })
		moving = append(kept, tasklogic.Without(moving, kept...)...)
	}
	tk.rememberBy(moving...) // the undo of a keep task's done sends its history back
	m := tk.statusMoves(user, active, set)
	for _, t := range moving {
		old := t.Clone()
		active, closed = tk.moveStatus(m, t, old, st, active, closed)
		undos.Note(old, t, nil, nil)
	}
	msg := commitwords.TasksCompleted.Say()
	switch st {
	case tasklogic.StatusOpen:
		tasklogic.PlaceReopened(active, moving)
		msg = commitwords.TasksReopened.Say()
	case tasklogic.StatusWontDo:
		msg = commitwords.TasksClosedWontDo.Say()
	}
	if err := tk.TaskFiles.WriteBothLocked(user, active, closed, msg); err != nil {
		return nil, err
	}
	return append(append([]*access.Task{}, moving...), left...), nil // none: an empty list, not nil
}

// ---- the manual order ----

// ReorderTasks puts the open tasks ids, in that order, at pos in the manual
// order (tasklogic.MoveTo: what a move in a list's view does, POST
// /api/tasks/reorder's moves), in one commit by user; the MCP tools'
// update_task. Returns those tasks, as written, in that order.
func (tk *Tasks) ReorderTasks(user access.Asker, ids []string, pos tasklogic.OrderPos, message commitwords.Subject) ([]*access.Task, error) {
	if err := tk.MayWriteTasks(user); err != nil {
		return nil, err
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	active, err := tk.TaskFiles.ReadOpenStrict(user, pos.Refs(ids)...)
	if err != nil {
		return nil, err
	}
	if err := tasklogic.MoveTo(active, ids, pos); err != nil {
		return nil, err
	}
	byRef := tasklogic.ByRef(active)
	moved := make([]*access.Task, 0, len(ids))
	for _, id := range ids {
		if t := byRef(id); !slices.Contains(moved, t) {
			moved = append(moved, t)
		}
	}
	return moved, tk.TaskFiles.WriteOpenLocked(user, active, message)
}

// PlaceTasks makes the moves of open tasks in the manual order, each
// between its two neighbours (tasklogic.PlaceTasks: a task or neighbour no
// longer there counts as none), in one commit by user.
func (tk *Tasks) PlaceTasks(user access.Asker, moves []tasksyntax.TaskMove) error {
	var named []taskmodel.TaskRef
	for _, m := range moves {
		for _, id := range []string{m.ID, m.After, m.Before} {
			if id != "" {
				named = append(named, place.ParseTaskRef(id))
			}
		}
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	active, err := tk.TaskFiles.ReadOpenStrict(user, named...)
	if err != nil {
		return err
	}
	tasklogic.PlaceTasks(active, moves)
	return tk.TaskFiles.WriteOpenLocked(user, active, commitwords.TasksReordered.Say())
}
