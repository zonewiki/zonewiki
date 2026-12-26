// Task writes: creating, changing, commenting on and deleting tasks, as
// functions the /api/tasks routes (tasksapi.go) and the MCP tools
// (mcptasks.go) share. What a write's fields do to a task is
// taskfields.go's, many tasks changed in one write are taskbatch.go's, the
// undo from Changes is taskundo.go's.

package tasks

import (
	"slices"
	"strings"
	"sync"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/oplog"
	"zonewiki/internal/refusal"
	"zonewiki/internal/render"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"
)

// CreateTask: a new open task from the fields in data (as the API takes
// them); the MCP tools share it.
//
//zone:complex 20
func (tk *Tasks) CreateTask(user access.Asker, data jsonobj.Obj, message commitwords.Subject) (*access.Task, error) {
	title := ""
	if data.Has("title") {
		var err error
		if title, err = tasklogic.AsStr(data["title"], "title"); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(title) == "" {
		return nil, refusal.Refuse(msgTaskTitleEmpty)
	}
	pos, positioned, err := tasklogic.PositionField(data)
	if err != nil {
		return nil, err
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	t := tk.newTask()
	if data.Has("id") && !data.Null("id") {
		id, err := tasklogic.AsStr(data["id"], "id")
		if err != nil {
			return nil, err
		}
		if t.ID, err = tk.dialogIDLocked(user, id, t.ID); err != nil {
			return nil, err
		}
	}
	own, err := tk.applyTaskFields(user, t, data, true)
	if err != nil {
		return nil, err
	}
	t.History = []HistoryEntry{} // its first dates are not changes
	tk.LogEvent(t, user.Name, "created", "", "")
	t.CreatedBy = user.Name // who gave it, when it is someone else's to do
	named := tk.logMentions(t, user, "", t.Description)
	active, err := tk.TaskFiles.ReadOpenStrict(user)
	if err != nil {
		return nil, err
	}
	active = append(active, t)
	// position: where it goes in the manual order; without, at the top, as
	// a new task goes.
	if !positioned && t.SortOrder == nil {
		pos, positioned = tasklogic.OrderPos{At: "top"}, true
	}
	if positioned {
		if err := tasklogic.MoveTo(active, []string{t.ID}, pos); err != nil {
			return nil, err
		}
	}
	if err := tk.writeNewTaskLocked(user, t, active, message); err != nil {
		return t, own.KeepAfter(err)
	}
	notKept := own.Keep()
	tk.tellTaskWritten(TaskWrite{By: user.Name, Task: t, Named: named})
	return t, notKept
}

// dialogIDLocked: the id a new task of user's gets that was sent with the
// id its dialog made up, so that the files pasted there before it was saved
// are its files (TaskUploadPlace): that one, where it is of Zonewiki's
// form, no task has it, a closed private space's neither, and its folder, if it has one, is user's: the files
// they pasted (SeesTaskFiles), not another's nor a deleted task's; else the
// task is refused. While a space can't be read, an id found nowhere may be
// one of its tasks' (which a second task of that id would hide, or show its
// files), and so may one whose folder's uploader can't be told (UnsavedBy): then it stays only where user claimed it for this task, as no task
// has had it since (OwnUnsaved), and the task gets made, the server's own,
// otherwise. A create sent twice then may make two tasks. The caller holds
// the task files' lock.
func (tk *Tasks) dialogIDLocked(user access.Asker, id, made string) (string, error) {
	if !tasklogic.UUID4RE.MatchString(id) {
		return "", refusal.Refuse(msgTaskIdNotNew)
	}
	ids, err := tk.TaskFiles.TakenLocked([]string{id})
	taken := ids[id]
	if err == nil && !taken {
		var held bool
		if held, err = tk.TaskFolderHolds(id); held {
			_, err = tk.UnsavedBy(id)
			taken = err == nil && !tk.SeesTaskFiles(user, id)
		}
	}
	switch {
	case taken:
		return "", refusal.RefuseAs(refusal.RefusedExists, msgTaskIdExists)
	case err != nil && tk.OwnUnsaved(user, id):
		return id, nil
	case err != nil:
		oplog.Logf("whether the id of a new task is free can't be told, so it gets another: %v", err)
		return made, nil
	}
	return id, nil
}

// writeNewTaskLocked writes the open tasks active with the new task t in
// them, by user, in one commit with the registry written to make the list
// general of t's place where t starts it and it isn't there yet
// (writtenList). A registry that can't be read refuses the task, before
// anything is written. The caller holds the task files' lock.
func (tk *Tasks) writeNewTaskLocked(user access.Asker, t *access.Task, active []*access.Task, message commitwords.Subject) error {
	var made []string
	if !t.Owner.Personal() && tasksyntax.IsGeneral(t.List) {
		path, err := tk.EnsureGeneralLocked(t.Owner)
		if err != nil {
			return err
		}
		made = tasksyntax.NonEmpty([]string{path})
	}
	return tk.TaskFiles.WriteOpenLocked(user, active, message, made...)
}

// findForWriteLocked: the task with id (404 when user sees none such), and
// what a write of it takes: the open tasks user sees and, when it is a
// closed one, the closed tasks of its file (TaskFiles.ReadTaskForWriteLocked):
// not every closed task of the wiki.
func (tk *Tasks) findForWriteLocked(user access.Asker, id string) (active, closed []*access.Task, task *access.Task, err error) {
	if active, closed, err = tk.TaskFiles.ReadTaskForWriteLocked(user, id); err != nil {
		return
	}
	for _, t := range slices.Concat(active, closed) {
		if t.ID == id {
			return active, closed, t, nil
		}
	}
	return nil, nil, nil, refusal.ErrNotFound
}

// UpdateTask: ChangeTask of fields alone: a task's fields and status (complete, won't do, skip,
// reopen) from data as the API takes it; suffix follows the commit message
// (the MCP tools' summary).
func (tk *Tasks) UpdateTask(user access.Asker, id string, data jsonobj.Obj, suffix commitwords.Subject) (*access.Task, error) {
	return tk.ChangeTask(user, id, tasklogic.TaskChange{Data: data, Suffix: suffix})
}

// ChangeTask makes the change c of the task id: UpdateTask with a comment
// or a place in My tasks beside the fields.
func (tk *Tasks) ChangeTask(user access.Asker, id string, c tasklogic.TaskChange) (*access.Task, error) {
	if c.Comment != nil {
		text, err := tasklogic.CommentText(*c.Comment)
		if err != nil {
			return nil, err
		}
		c.Comment = &text
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	return tk.updateTaskLocked(user, id, c)
}

// changeTaskFields: the fields in data on the task t, as every write that
// changes a task's fields makes them, one task's (updateTaskLocked) or
// several's (ChangeTasks): the text is the one the change started
// from (tasklogic.TextUnchanged: or it is a conflict), the closing an undo
// takes back the one the task has (tasklogic.UndoneClosing: likewise), the
// fields are applied, and who the description names now is logged. Returns
// them, to be told once the task is written (TaskWrite.Named), and what is
// kept then in user's own files (Own).
func (tk *Tasks) changeTaskFields(user access.Asker, t *access.Task, data jsonobj.Obj) (named []string, own Own, err error) {
	tk.rememberBy(t) // an undo sends its comments and history back (taskby.go)
	if err := tasklogic.TextUnchanged(t, data); err != nil {
		return nil, nil, err
	}
	if err := tasklogic.UndoneClosing(t, data, user.Name); err != nil {
		return nil, nil, err
	}
	described := t.Description
	if own, err = tk.applyTaskFields(user, t, data, false); err != nil {
		return nil, nil, err
	}
	return tk.logMentions(t, user, described, t.Description), own, nil
}

// sentBack: an undo sends the old history back with the old fields: of
// the entries Zonewiki has had for the task, with what others did since
// (knownHistory). Who made it is
// the task's created_by, which no history sent changes.
func (tk *Tasks) sentBack(user access.Asker, t *access.Task, data jsonobj.Obj) {
	if data.Has("history") {
		t.History = tk.knownHistory(user.Name, t, sentHistory(tasklogic.CleanHistory(data["history"]), t.History))
		tk.checkBy(user.Name, t)
	}
}

// AssignedBefore: who had each task (by id) before a write; a task the
// write made is not in it.
// Open to the doors as a type they are handed.
//
//zone:door
type AssignedBefore map[string]string

// TaskWrite: what a task write that went through tells the layer above it
// (Hooks.TaskWritten): By wrote Task (as written); Before, who had it
// before, by id (nil for a new task); Named, who its text names
// (logMentions); and, when Commented, the comment's text as the file
// holds it (tasklogic.CommentText), Edited where it was there before with
// another: only who it names now is told, no one of a comment.
// Open to news, whose tells follow it, and to the tests of search, news and
// spaces, whose test wikis' hooks take it.
//
//zone:door news search_test news_test spaces_test
type TaskWrite struct {
	By        string
	Task      *access.Task
	Before    AssignedBefore
	Named     []string
	Comment   string
	Commented bool
	Edited    bool
}

// Hooks: what content tells the layers above, handed to New and
// never nil.
// Open to the tests of search, news and spaces, whose test wikis hand them
// to content.New as NewWiki does.
//
//zone:door search_test news_test spaces_test
type Hooks struct {
	// TaskWritten: told of every task write that went through (CreateTask,
	// updateTaskLocked, AddComment, EditComment), after its commit, under
	// TaskFiles' lock still, and of a comment beside fields as of a second write; of
	// several tasks one user changed in one commit (ChangeTasks) at once, as
	// who is given several gets one mail; news's TaskWritten (package news),
	// which NewWiki hands in through the wiki's own taskWritten.
	TaskWritten func(...TaskWrite)
}

// tellTaskWritten: the hook TaskWritten told of writes (Hooks).
func (tk *Tasks) tellTaskWritten(writes ...TaskWrite) {
	tk.hooks.TaskWritten(writes...)
}

// updateTaskLocked: ChangeTask under the task files' lock, which the caller
// holds, c's comment as CommentText gives it: what is asked is read (the
// status, the position), the task found, a status it can't take refused
// (closedOtherwise), whether a look at it is noted or taken back (applySeen), its
// fields changed, its status moved (moveStatus) and its place in the order,
// the comment added (after the next copy of a repeating task is made: it
// isn't that one's), its place in My tasks asked
// (minePlaceRefused); then it is written in a commit that says what changed
// (tasklogic.StatusMessage), the look and the follow are kept in user's own
// files (Own), and who it was given to and who it names are told. An error
// with the task: it may be written (OwnNotKept: it is).
//
//zone:complex 19
func (tk *Tasks) updateTaskLocked(user access.Asker, id string, c tasklogic.TaskChange) (*access.Task, error) {
	data := c.Data
	st, err := tasklogic.StatusAsked(data)
	if err != nil {
		return nil, err
	}
	pos, positioned, err := tasklogic.PositionField(data)
	if err != nil {
		return nil, err
	}
	active, closed, t, err := tk.findForWriteLocked(user, id)
	if err != nil {
		return nil, err
	}
	if err := closedOtherwise(t, st); err != nil {
		return nil, err
	}
	before, space, old := AssignedBefore{t.ID: t.Assignee}, t.Owner, t.Clone()
	data, kept, err := tk.takenBack(user, t, data)
	if err != nil {
		return nil, err
	}
	look, err := tk.applySeen(user, t, data)
	if err != nil {
		return nil, err
	}
	named, own, err := tk.changeTaskFields(user, t, data)
	if err != nil {
		return nil, err
	}
	didSkip := st == tasklogic.StatusSkip && t.IsOpen()
	was := map[string]bool{} // the open tasks before: a copy the write makes is none of them
	for _, x := range active {
		was[x.ID] = true
	}
	active, closed = tk.moveStatus(tk.statusMoves(user, active, nil), t, old, st, active, closed)
	if err := placeChanged(active, t, was, space, pos, positioned); err != nil {
		return nil, err
	}
	tk.sentBack(user, t, data)
	c.Undos.Note(old, t, data, kept)
	commented := TaskWrite{By: user.Name, Task: t}
	if c.Comment != nil {
		commented = tk.addComment(user, t, *c.Comment)
	}
	if c.Mine != nil {
		if err := tk.minePlaceRefused(user, active, t.ID, *c.Mine); err != nil {
			return nil, err
		}
	}
	msg := tasklogic.StatusMessage(data, st, didSkip)
	if len(data) == 0 && c.Comment != nil {
		msg = commitwords.TaskCommented.Say()
	} else if tk.otherSpace(space, t.Owner) {
		msg = tasklogic.MovedMessage(msg, false)
	}
	own = append(look, own...)
	if err := tk.TaskFiles.WriteBothLocked(user, active, closed, msg+c.Suffix); err != nil {
		return t, own.KeepAfter(err)
	}
	notKept := own.Keep()
	tk.tellTaskWritten(TaskWrite{By: user.Name, Task: t, Before: before, Named: named})
	if commented.Commented {
		tk.tellTaskWritten(commented)
	}
	return t, notKept
}

// placeChanged puts the task t, changed by a write, in the manual order of
// the open tasks active, was those before it, by id, and space the owner t
// had: one reopened without a place on top (tasklogic.PlaceReopened); then
// at pos where positioned, which only an open task can be (still, or
// reopened by this write); without one, a task that came into another space
// goes on top there, as a new one does (tasklogic.PutOnTop). So does the
// next copy of a repeating task the write closed there: it took its number
// from the task, which was its old space's (placeArrived).
func placeChanged(active []*access.Task, t *access.Task, was map[string]bool, space access.Owner, pos tasklogic.OrderPos, positioned bool) error {
	if t.IsOpen() && !was[t.ID] {
		tasklogic.PlaceReopened(active, []*access.Task{t})
	}
	if !t.IsOpen() && t.Owner != space {
		tasklogic.PutOnTop(active, tasklogic.SelectTasks(active, func(x *access.Task) bool { return !was[x.ID] }))
	}
	if positioned {
		return placeItself(active, t, pos)
	}
	placeArrived(active, []*access.Task{t}, map[*access.Task]access.Owner{t: space})
	return nil
}

// placeArrived: those of the tasks changed that a write took into another
// space, by the owner each had (space), have their place there: the open
// ones on top, together (tasklogic.PutOnTop), a closed one none
// (tasklogic.LeftItsSpace). active: every open task the write has.
func placeArrived(active, changed []*access.Task, space map[*access.Task]access.Owner) {
	var arrived []*access.Task
	for _, t := range changed {
		switch {
		case t.Owner == space[t]:
		case t.IsOpen():
			arrived = append(arrived, t)
		default:
			tasklogic.LeftItsSpace(t)
		}
	}
	tasklogic.PutOnTop(active, arrived)
}

// placeItself: the task t put at pos among the open tasks active
// (tasklogic.MoveTo), and no other owner's task of its id.
func placeItself(active []*access.Task, t *access.Task, pos tasklogic.OrderPos) error {
	return tasklogic.MoveTo(tasklogic.SelectTasks(active, func(x *access.Task) bool { return x == t || x.ID != t.ID }), []string{t.ID}, pos)
}

// applySeen: seen, the user opened a task that has news for them (the
// browser says so: markSeen in js/taskdata.js). Noted once, so it is no
// longer new to them, and whoever gave it reads in its History that it
// arrived. For any other task it says nothing. Refused where seen is no
// yes or no. Kept once the task is written (own), so that a look never
// covers a change that isn't in the file.
func (tk *Tasks) applySeen(user access.Asker, t *access.Task, data jsonobj.Obj) (own Own, err error) {
	seen, err := tasklogic.BoolField(data, "seen")
	if err != nil {
		return nil, err
	}
	if seen && tk.NewsFor(t, user).Kind != "" {
		// Their look is theirs: kept beside the tasks (taskseen.go), so this
		// writes no task and commits nothing.
		own = append(own, func() error { tk.MarkSeen(user.Name, t); return nil })
	}
	// seen false: that look taken back (Mark unread and Undo on Updates):
	// the task has the news again that it had before it.
	if !seen && data.Has("seen") && user.Name != "" {
		own = append(own, func() error { return tk.unseeTask(user.Name, t.ID) })
	}
	return own, nil
}

// closedOtherwise: refused where st would close the closed task t another
// way than it is: it is reopened first, which also takes away the next
// occurrence its closing made. The status it has already is no refusal: for
// Skip that is a task whose last closing was one.
func closedOtherwise(t *access.Task, st tasklogic.Status) error {
	if t.IsOpen() || st == tasklogic.StatusNone || st == tasklogic.StatusOpen {
		return nil
	}
	if !t.WontDo {
		if st == tasklogic.StatusDone {
			return nil
		}
		return refusal.Refuse(msgTaskAlreadyDone)
	}
	if st == tasklogic.StatusWontDo || st == tasklogic.StatusSkip && tasklogic.LastClosing(t).Event == "skipped" {
		return nil
	}
	return refusal.Refuse(msgTaskAlreadyWontDo)
}

// statusMoves: what the status moves of one write share: by whom and when;
// the open tasks as the write read them and the occurrences it made since,
// as one it closes itself is one of its series still, which goes on with the
// one made for it (seriesGoesOn); the ids of the tasks no reopening takes
// away; and every task's record (TaskRecords, whole: all could be
// read), looked at once and only where one is needed.
type statusMoves struct {
	user    access.Asker
	stamp   string
	open    []*access.Task
	protect map[string]bool
	records func() (all []*TaskRecord, whole bool)
}

// statusMoves: those of user's write now, which read the open tasks open.
func (tk *Tasks) statusMoves(user access.Asker, open []*access.Task, protect map[string]bool) *statusMoves {
	return &statusMoves{user, tk.Timestamp(), slices.Clip(open), protect, sync.OnceValues(func() ([]*TaskRecord, bool) {
		all, _, whole := tk.TaskRecords()
		return all, whole
	})}
}

// moveStatus: the task t with the status st, between the open tasks
// (active) and the closed ones, which it returns: skipped (the next
// occurrence spawned), closed as won't do, completed (a keep task back in
// the pool), or reopened, its place in the order the caller's to give
// (tasklogic.PlaceReopened). A status it has already changes nothing; one a
// closed task can't take is refused before (closedOtherwise).
// was: t as the write read it (uncompleteTask).
func (tk *Tasks) moveStatus(m *statusMoves, t, was *access.Task, st tasklogic.Status, active, closed []*access.Task) ([]*access.Task, []*access.Task) {
	if !t.IsOpen() {
		if st == tasklogic.StatusOpen {
			// Reopen (also takes away what a skip spawned).
			active = append(tk.uncompleteTask(m, t, was, active), t)
			closed = tasklogic.Without(closed, t)
		}
		return active, closed
	}
	var spawned *access.Task
	switch st {
	case tasklogic.StatusSkip:
		// Skip this occurrence: archived as won't-do, the next one spawned
		// (a plain won't-do ends the series).
		tk.LogEvent(t, m.user.Name, "skipped", "", "")
		spawned = tk.spawnRecurring(m, t, true)
		t.ClosedAt, t.WontDo = m.stamp, true
	case tasklogic.StatusWontDo:
		// Won't do: to closed, abandoned; no next occurrence.
		t.ClosedAt, t.WontDo = m.stamp, true
		tk.LogEvent(t, m.user.Name, "wontdo", "", "")
	case tasklogic.StatusDone:
		if t.Keep {
			tk.keepDone(m.user, t) // stays open, back in the pool
			return active, closed
		}
		spawned = tk.completeTask(m, t)
	default:
		return active, closed
	}
	active = tasklogic.Without(active, t)
	if spawned != nil {
		active = append(active, spawned)
		m.open = append(m.open, spawned)
	}
	return active, append(closed, t)
}

// otherSpace: a task of from that goes to to changes its space.
func (tk *Tasks) otherSpace(from, to access.Owner) bool {
	return tk.OwnerPlace(from) != tk.OwnerPlace(to)
}

// ToggleNoteCheck ticks or unticks a checkbox of a task's notes, the one a
// view shows at idx with key (render.TaskOfView), as on says
// (render.ToggleNthCheckbox); one that is so already writes nothing, one
// that isn't there or can't be told (the notes changed since they were
// drawn) is refused.
func (tk *Tasks) ToggleNoteCheck(user access.Asker, id string, idx int, key *string, on *bool) (*access.Task, error) {
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	_, _, t, err := tk.findForWriteLocked(user, id)
	if err != nil {
		return nil, err
	}
	text := t.Description
	if idx = render.TaskOfView(text, idx, key, false, oplog.Logf); idx < 0 {
		return nil, refusal.RefuseAs(refusal.RefusedConflict, msgTaskCheckGone)
	}
	toggled := render.ToggleNthCheckbox(text, idx, on, false, tk.Now(), user.Name, oplog.Logf)
	if toggled == text {
		return t, nil
	}
	data := jsonobj.Obj{}
	data.Set("description", toggled)
	return tk.updateTaskLocked(user, id, tasklogic.TaskChange{Data: data})
}

// AddComment adds a comment (a status line) to a task, open or done.
func (tk *Tasks) AddComment(user access.Asker, id string, text string, message commitwords.Subject) (*access.Task, error) {
	s, err := tasklogic.CommentText(text)
	if err != nil {
		return nil, err
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	active, closed, t, err := tk.findForWriteLocked(user, id)
	if err != nil {
		return nil, err
	}
	commented := tk.addComment(user, t, s)
	if err := tk.TaskFiles.WriteBothLocked(user, active, closed, message); err != nil {
		return t, err
	}
	tk.tellTaskWritten(commented)
	return t, nil
}

// addComment puts user's comment text (CommentText's) on the task t, which
// the caller writes; what to tell the hook once it is written.
func (tk *Tasks) addComment(user access.Asker, t *access.Task, text string) TaskWrite {
	t.Comments = append(tasklogic.CleanCommentList(t.Comments),
		Comment{ID: tasklogic.NewCommentID(), At: tk.Now().Format("2006-01-02T15:04"), By: user.Name, Text: text})
	return TaskWrite{By: user.Name, Task: t, Named: tk.logMentions(t, user, "", text), Comment: text, Commented: true}
}

// EditComment gives the comment cid of the task id, open or closed, the
// text (CommentText's), where it still says what the edit started from (was;
// tasklogic.CommentUnchanged); one without an id is told by was, and gets the
// id cid (tasklogic.TaskComment). Only its author may (MayChangeComment).
func (tk *Tasks) EditComment(user access.Asker, id, cid string, was *Comment, text string) (*access.Task, error) {
	text, err := tasklogic.CommentText(text)
	if err != nil {
		return nil, err
	}
	return tk.changeComment(user, id, cid, was, &text, nil)
}

// DeleteComment takes the comment cid (or was, as in EditComment) off the
// task id: its author's to do, or the space's owners' (MayChangeComment).
// undos (nil: nobody asks) is told of it, for the undo (takenBack).
func (tk *Tasks) DeleteComment(user access.Asker, id, cid string, was *Comment, undos tasklogic.Undos) (*access.Task, error) {
	return tk.changeComment(user, id, cid, was, nil, undos)
}

// changeComment: EditComment with the new text, DeleteComment where it is
// nil. It takes TaskFiles' lock. Once written, an edit tells the hook, with
// who the text names that the one before didn't (logMentions); a delete
// tells no one.
func (tk *Tasks) changeComment(user access.Asker, id, cid string, was *Comment, text *string, undos tasklogic.Undos) (*access.Task, error) {
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	active, closed, t, err := tk.findForWriteLocked(user, id)
	if err != nil {
		return nil, err
	}
	i, err := tasklogic.TaskComment(t, cid, was)
	if err != nil {
		return nil, err
	}
	if !tk.MayChangeComment(user, t, t.Comments[i], text == nil) {
		return nil, errNotYourComment
	}
	if text != nil {
		if err := tasklogic.CommentUnchanged(t.Comments[i], was, *text); err != nil {
			return nil, err
		}
	}
	tk.rememberBy(t) // an import may bring the comment, or its old text, back
	if text == nil {
		var off tasklogic.DeletedComment
		t.Comments, off = tasklogic.TakeOff(t.Comments, i)
		tk.rememberDeleted(user, id, off)
		undos.NoteDeleted(id, off)
		return t, tk.TaskFiles.WriteBothLocked(user, active, closed, commitwords.TaskCommentDeleted.Say())
	}
	named := tk.logMentions(t, user, t.Comments[i].Text, *text)
	t.Comments[i].Text = *text
	if err := tk.TaskFiles.WriteBothLocked(user, active, closed, commitwords.TaskCommentEdited.Say()); err != nil {
		return t, err
	}
	tk.tellTaskWritten(TaskWrite{By: user.Name, Task: t, Named: named, Comment: *text, Commented: true, Edited: true})
	return t, nil
}

// noteBrought: user imported the tasks.
func (tk *Tasks) noteBrought(user string, tasks []*access.Task) {
	tk.Brought.Lock()
	defer tk.Brought.Unlock()
	for _, t := range tasks {
		b := broughtTask{t.ID, t.Owner}
		if _, ok := tk.Brought.By[b]; !ok {
			tk.Brought.order = append(tk.Brought.order, b)
		}
		tk.Brought.By[b] = user
	}
	if over := len(tk.Brought.order) - tasklogic.BroughtMax; over > 0 {
		for _, b := range tk.Brought.order[:over] {
			delete(tk.Brought.By, b)
		}
		tk.Brought.order = slices.Clone(tk.Brought.order[over:])
	}
}

// mayDeleteTask: user may delete the task t for good: a task of their own
// (a private one, or one they made, which is also what takes back a task
// just made: the editor's Make task); one by no one (from before users);
// its space's owners any of its tasks (OwnsTasksAt; an admin only as one of
// them); and what they imported, while Zonewiki runs (the import's undo). A
// task someone else made is closed (Won't do), not deleted: others have
// seen it. Asked as a write is (UnderBoth).
func (tk *Tasks) MayDeleteTask(user access.Asker, t *access.Task) bool {
	if tk.UnderBoth(user, func(u access.Asker) bool {
		return t.Owner.Personal() || t.CreatedBy == u.Name || t.CreatedBy == "" || tk.OwnsTasksAt(u, tk.OwnerPlace(t.Owner))
	}) {
		return true
	}
	tk.Brought.Lock()
	defer tk.Brought.Unlock()
	return tk.Brought.By[broughtTask{t.ID, t.Owner}] == user.Name
}

// DeleteTask deletes the task id for good, as user, in a commit with
// message, or does nothing where they see none; it takes TaskFiles' lock.
// Of two owners' tasks of one id it is the first, as for every write by an
// id (findForWriteLocked), and the rights are asked for that one.
func (tk *Tasks) DeleteTask(user access.Asker, id string, message commitwords.Subject) error {
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	active, closed, err := tk.TaskFiles.ReadTaskForWriteLocked(user, id)
	if err != nil {
		return err
	}
	first := tasklogic.FirstOfIDs(slices.Concat(active, closed), map[string]bool{id: true}, func(*access.Task) bool { return true })
	if err := tk.mayDeleteEach(user, first); err != nil {
		return err
	}
	return tk.TaskFiles.WriteBothLocked(user, tasklogic.Without(active, first...), tasklogic.Without(closed, first...), message)
}

// mayChangeTask: user may write in the space the task t is in (one of two
// owners' tasks of one id: tasklogic.FirstOfIDs).
func (tk *Tasks) mayChangeTask(user access.Asker, t *access.Task) bool {
	return tk.MayWriteTasksAt(user, tk.OwnerPlace(t.Owner)) == nil
}

// DeleteTasks deletes the tasks ids for good, open or closed, in one
// commit with message; it takes TaskFiles' lock. Of two owners' tasks of
// one id only the first that user may delete goes. If one of them is one
// user may not delete (MayDeleteTask: a task someone else made is closed
// instead), nothing is deleted.
func (tk *Tasks) DeleteTasks(user access.Asker, ids []string, message commitwords.Subject) error {
	set := tasklogic.IDSet(ids)
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	active, closed, err := tk.TaskFiles.ReadTasksForWriteLocked(user, set)
	if err != nil {
		return err
	}
	gone := tasklogic.FirstOfIDs(slices.Concat(active, closed), set, func(t *access.Task) bool {
		return tk.MayDeleteTask(user, t) && tk.mayChangeTask(user, t)
	})
	if err := tk.mayDeleteEach(user, gone); err != nil {
		return err
	}
	return tk.TaskFiles.WriteBothLocked(user, tasklogic.Without(active, gone...), tasklogic.Without(closed, gone...), message)
}

// mayDeleteEach: ErrNotYours where user may not delete one of the tasks gone;
// else each is remembered, so an undo of their delete brings it back
// (rememberBy).
func (tk *Tasks) mayDeleteEach(user access.Asker, gone []*access.Task) error {
	for _, t := range gone {
		if !tk.MayDeleteTask(user, t) {
			return tasklogic.ErrNotYours
		}
		tk.rememberBy(t)
	}
	return nil
}
