// The MCP tools create_task and update_task: what was asked, where the task
// goes, the write and the answer's text.

package mcp

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
)

func (tl *Tools) createTaskTool(args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	args = givenArgs(args)
	if _, err := strArg(args, "title", true); err != nil {
		return "", err
	}
	data, err := tl.taskFields(args)
	if err != nil {
		return "", err
	}
	if err := tl.listReached(fieldList(data), user); err != nil {
		return "", err
	}
	if err := tl.assignedInInbox(data, user); err != nil {
		return "", err
	}
	// A position in the manual order, in the same commit; without, on top,
	// as a new task goes.
	pos, err := tl.positionArg(args, user)
	if err != nil {
		return "", err
	}
	if pos != nil {
		data.Set("position", pos.Field())
	}
	msg, err := commitMsg(commitwords.TaskCreated.Say(), args)
	if err != nil {
		return "", err
	}
	task, err := tl.wk.Tasks.CreateTask(user, data, msg)
	if task == nil {
		return "", err
	}
	// With an error too: the web's handler shows the task only where the
	// store placed it (a commit that failed), so a retry finds it rather
	// than makes it twice; any other error replaces it.
	head := "Created (today is " + tasksyntax.IsoDay(tl.wk.Tasks.Today()) + ")."
	if pos != nil {
		head += " " + tl.positionText(task, user)
	}
	return head + "\n\n" + tl.mcpTaskText(tl.wk.Tasks.TaskNames(user), task, base, user, tl.wk.Tasks.TaskLists(user)) + unversionedOf(tl.wk.Tasks.GitIgnoredTasks(task)).note() + tl.tagHints(task, user), err
}

// assignedInInbox: as c t in the browser: without a list, a new task goes
// into the user's Inbox, which is theirs alone. A task for
// someone else needs a shared list (their own is theirs as it is): say
// which there are rather than refuse with the write's own words.
func (tl *Tools) assignedInInbox(data jsonobj.Obj, user asker.Asker) error {
	if data.Has("assignee") && !data.Null("assignee") && !tl.wk.Tasks.InboxOwner(user).Shared() {
		s, _ := tasklogic.AsStr(data["assignee"], "assignee")
		ref, _ := tasklogic.AsStr(data["list"], "list")
		lists := tl.wk.Tasks.TaskLists(user)
		if name := taskmodel.CleanAssignee(s); name != "" && name != "none" && name != "me" && name != user.Name && (!data.Has("list") || data.Null("list") || tasksyntax.CleanList(ref) == "" || tasksyntax.IsInbox(ref, lists)) {
			return tl.sharedListNeeded(user, lists)
		}
	}
	return nil
}

// sharedListNeeded: the refusal of a task assigned to someone else in the
// Inbox, naming the shared lists of lists the user writes in.
func (tl *Tools) sharedListNeeded(user asker.Asker, lists map[string]wiki.ListInfo) error {
	var shared []string
	read := false // a shared list the user only reads
	for _, r := range tasksyntax.SortedKeys(lists) {
		if l := lists[r]; !l.Private() && tl.wk.Access.CanWriteList(user, l) {
			shared = append(shared, r)
		} else if !l.Private() {
			read = true
		}
	}
	if len(shared) == 0 && read {
		return ToolErr("A task assigned to someone else has to be in a shared list, and of those there is none the user writes in")
	} else if len(shared) == 0 {
		return ToolErr("A task assigned to someone else has to be in a shared list, and this wiki has none: make one with create_task_list, then pass it as list")
	}
	return ToolErr("A task assigned to someone else has to be in a shared list (without one it is in the user's Inbox, which only they see). Pass list: " + strings.Join(shared, ", "))
}

// positionArg: the position in the manual order that position, after or
// before gives (one of them), as the tasks API takes it (tasklogic.PositionField);
// nil for none. after and before name a task as findTask finds it: one the
// user sees, so one they don't is no task here either.
func (tl *Tools) positionArg(args jsonobj.Obj, user asker.Asker) (*wiki.OrderPos, error) {
	var given []string
	for _, k := range []string{"position", "after", "before"} {
		if args.Has(k) && !args.Null(k) {
			given = append(given, k)
		}
	}
	if len(given) == 0 {
		return nil, nil
	}
	if len(given) > 1 {
		return nil, ToolErr("Give one of position, after and before, not " + strings.Join(given, " and "))
	}
	s, err := strArg(args, given[0], true)
	if err != nil {
		return nil, err
	}
	if given[0] == "position" {
		if s = strings.ToLower(strings.TrimSpace(s)); s != "top" && s != "bottom" {
			return nil, ToolErr("position must be top or bottom")
		}
		return &wiki.OrderPos{At: s}, nil
	}
	by, err := tl.findTask(s, user)
	if err != nil {
		return nil, err
	}
	if !by.IsOpen() {
		return nil, ToolErr("“" + by.Title + "” is closed: only open tasks have a position in the manual order")
	}
	return &wiki.OrderPos{At: given[0], Task: tasklogic.RefText(by)}, nil
}

// positionText: where task is now in its list's manual order, as the
// list's view shows it: between which of the list's ranked tasks.
func (tl *Tools) positionText(task *access.Task, user asker.Asker) string {
	var ranked []*access.Task
	for _, t := range tl.wk.Access.TaskFiles.Open(user) {
		if t.SortOrder != nil && t.List == task.List && t.Owner == task.Owner {
			ranked = append(ranked, t)
		}
	}
	slices.SortStableFunc(ranked, func(a, b *access.Task) int { return cmp.Compare(*a.SortOrder, *b.SortOrder) })
	i := slices.IndexFunc(ranked, func(t *access.Task) bool { return t.ID == task.ID })
	if i < 0 {
		return ""
	}
	where := "the Inbox"
	if list := tasksyntax.TaskListRef(task, tl.wk.Tasks.TaskLists(user)); list != "" {
		where = list
	}
	text := "In the manual order of " + where + " it comes "
	switch {
	case len(ranked) == 1:
		return "It is the only ranked task of " + where + "."
	case i == 0:
		text += "first, before “" + ranked[1].Title + "”"
	case i == len(ranked)-1:
		text += "last, after “" + ranked[i-1].Title + "”"
	default:
		text += "after “" + ranked[i-1].Title + "” and before “" + ranked[i+1].Title + "”"
	}
	return text + "."
}

// mineArg: update_task's mine: its position is in the user's own order of
// My tasks (PositionMine), not in the lists'. It goes with a position only.
func mineArg(args jsonobj.Obj, pos *wiki.OrderPos) (bool, error) {
	mine, err := boolArg(args, "mine")
	if err == nil && mine && pos == nil {
		err = ToolErr("mine goes with a position (position, after or before): it puts the task there in the user's own order of My tasks")
	}
	return mine, err
}

// minePositionText: where task is now in the user's own order of My tasks.
func (tl *Tools) minePositionText(task *access.Task, user asker.Asker) string {
	order := tl.wk.Tasks.MineOrder(user)
	i := slices.Index(order, task.ID)
	if i < 0 {
		return ""
	}
	title := map[string]string{}
	for _, t := range tl.wk.Access.TaskFiles.Open(user) {
		title[t.ID] = t.Title
	}
	text := "In the user's own order of My tasks it comes "
	switch {
	case len(order) == 1:
		return "It is the only task in My tasks."
	case i == 0:
		text += "first, before “" + title[order[1]] + "”"
	case i == len(order)-1:
		text += "last, after “" + title[order[i-1]] + "”"
	default:
		text += "after “" + title[order[i-1]] + "” and before “" + title[order[i+1]] + "”"
	}
	return text + "."
}

// taskStatusFields: a status as the tasks API's field and its value.
var taskStatusFields = map[string]struct {
	field string
	value bool
}{"done": {"completed", true}, "open": {"completed", false}, "wont_do": {"wont_do", true}, "skip": {"skip", true}}

// updateTaskTool: one task's fields, status, comment and position in the
// manual order; ids instead of id tags and moves several tasks
// (tasksBatchTool). A task is never deleted: wont_do closes one undone.
func (tl *Tools) updateTaskTool(args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	args = givenArgs(args)
	if args.Has("ids") {
		if args.Has("id") {
			return "", ToolErr("Give id or ids, not both")
		}
		if other := otherArgs(args, "ids", "add_tags", "remove_tags", "position", "after", "before", "mine", "summary"); len(other) > 0 {
			return "", ToolErr("With ids only add_tags and remove_tags or a position (position, after, before) work, not " + strings.Join(other, ", ") +
				"; change the rest one task (id) at a time")
		}
		return tl.tasksBatchTool(args, user)
	}
	u, err := tl.taskUpdateAsked(args, user)
	if err != nil {
		return "", err
	}
	task, err := tl.applyTaskUpdate(u, user)
	if err != nil {
		return "", err
	}
	return tl.taskUpdateText(u, task, base, user) + unversionedOf(tl.wk.Tasks.GitIgnoredTasks(task)).note(), nil
}

// taskUpdate: what update_task with id was asked for, read and checked
// (taskUpdateAsked).
type taskUpdate struct {
	task    *access.Task
	status  string      // as given, "" for none
	comment *string     // nil for none
	data    jsonobj.Obj // the tasks API's fields, the status's among them
	pos     *wiki.OrderPos
	mine    bool // pos is in the user's own order of My tasks
	suffix  commitwords.Subject
}

// taskUpdateAsked: update_task's arguments for one task, checked in the
// order an assistant is told of them; the task is one the user sees.
func (tl *Tools) taskUpdateAsked(args jsonobj.Obj, user asker.Asker) (*taskUpdate, error) {
	raw, err := strArg(args, "id", true)
	if err != nil {
		return nil, err
	}
	u := &taskUpdate{}
	if u.task, err = tl.findTask(raw, user); err != nil {
		return nil, err
	}
	u.status, _ = jsonobj.As[string](args["status"])
	if u.comment, err = commentArg(args); err != nil {
		return nil, err
	}
	if u.data, err = tl.taskFields(args); err != nil {
		return nil, err
	}
	if err := tl.listReached(fieldList(u.data), user); err != nil {
		return nil, err
	}
	if args.Has("status") {
		f, ok := taskStatusFields[u.status]
		if !ok {
			return nil, ToolErr("status must be open, done, wont_do, skip (a task can't be deleted: wont_do closes it undone)")
		}
		u.data.Set(f.field, f.value)
	}
	if u.pos, err = tl.positionArg(args, user); err != nil {
		return nil, err
	}
	if u.mine, err = mineArg(args, u.pos); err != nil {
		return nil, err
	}
	if err := u.oneCommit(); err != nil {
		return nil, err
	}
	if u.suffix, err = msgSuffix(args); err != nil {
		return nil, err
	}
	return u, nil
}

// oneCommit: why u isn't one commit's work: a position in the user's own
// order of My tasks (a commit of their own file) beside anything else, or
// nothing at all.
func (u *taskUpdate) oneCommit() error {
	fields := len(u.data) > 0 || u.comment != nil
	switch {
	case u.mine && fields:
		return ToolErr("A position with mine goes alone, without fields, a status or a comment: make two calls, first one with those, then one with id, the position and mine; nothing was done")
	case !fields && u.pos == nil:
		return ToolErr("Nothing to change: give the fields to set, a status, a comment or a position")
	}
	return nil
}

// applyTaskUpdate: u written, in one commit; the task as it is after. A
// position alone is a move, as a drop in a list's view is, and goes with
// fields or a comment into their commit; one in My tasks' order is the
// user's own, kept apart from the tasks (taskUpdateAsked: it comes alone).
func (tl *Tools) applyTaskUpdate(u *taskUpdate, user asker.Asker) (*access.Task, error) {
	if u.mine {
		return u.task, tl.wk.Tasks.PositionMine(user, []string{tasklogic.RefText(u.task)}, *u.pos, commitwords.MyTasksReordered.Say()+u.suffix)
	}
	if len(u.data) == 0 && u.comment == nil {
		moved, err := tl.wk.Tasks.ReorderTasks(user, []string{tasklogic.RefText(u.task)}, *u.pos, commitwords.TasksReordered.Say()+u.suffix)
		if err != nil {
			return nil, err
		}
		return moved[0], nil
	}
	c := tasklogic.TaskChange{Data: maps.Clone(u.data), Comment: u.comment, Suffix: u.suffix}
	if u.pos != nil {
		c.Data.Set("position", u.pos.Field())
	}
	task, err := tl.wk.Tasks.ChangeTask(user, tasklogic.RefText(u.task), c)
	if err != nil {
		return nil, moveHint(err)
	}
	return task, nil
}

// taskUpdateText: update_task's answer for one task: what was done, where
// it is now in the order it was moved in, the task, and the next
// occurrence a repeating task's done or skip made.
func (tl *Tools) taskUpdateText(u *taskUpdate, task *access.Task, base string, user asker.Asker) string {
	var did []string
	switch {
	case len(u.data) > 0:
		did = append(did, "Updated")
	case u.pos != nil:
		did = append(did, "Moved")
	}
	if u.comment != nil {
		did = append(did, "comment added")
	}
	head := strings.Join(did, ", ")
	head = strings.ToUpper(head[:1]) + head[1:] + "."
	if u.mine {
		head += " " + tl.minePositionText(task, user)
	} else if u.pos != nil {
		head += " " + tl.positionText(task, user)
	}
	if (u.data.Has("rec_interval") || u.data.Has("rec_from")) && !u.data.Has("rec_type") && task.Recurrence == nil {
		head += " It doesn't repeat, so repeat_every and repeat_from changed nothing: give repeat with them."
	}
	add, _ := tasklogic.AsStrList(u.data["add_tags"], "add_tags") // checked by the write
	remove, _ := tasklogic.AsStrList(u.data["remove_tags"], "remove_tags")
	head += notSpelledAnew(add, remove, task)
	lists := tl.wk.Tasks.TaskLists(user)
	names := tl.wk.Tasks.TaskNames(user)
	out := head + "\n\n" + tl.mcpTaskText(names, task, base, user, lists)
	if u.status == "done" || u.status == "skip" {
		if t := nextOccurrence(tl.wk.Access.TaskFiles.Open(user), task); t != nil {
			out += "\n\nNext occurrence:\n\n" + tl.mcpTaskText(names, t, base, user, lists)
		}
	}
	return out
}

// nextOccurrence: the open task of open that closing task made, in its own
// space, as another may have a task of the same id with one of its own; nil
// for none.
func nextOccurrence(open []*access.Task, task *access.Task) *access.Task {
	i := slices.IndexFunc(open, func(t *access.Task) bool {
		return t.SpawnedFrom == task.ID && t.Owner == task.Owner && t.IsOpen()
	})
	if i < 0 {
		return nil
	}
	return open[i]
}
