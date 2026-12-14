// Messages of the tasks (tasks.go, tasksapi.go, taskby.go, tasksyntax.go,
// tasksembed.go), in the order of their calls.

package content

// Making a task (CreateTask).
const (
	msgTaskTitleEmpty message = "Title cannot be empty"
	msgTaskIdNotNew   message = "id must be a new task's id as Zonewiki makes them (a version 4 UUID); leave it out"
	msgTaskIdExists   message = "There is a task with this id already"
)

// Changing a task's text and order (applyText, tasklogic.ApplyOrder).
const (
	msgTaskCommentsNotList message = "comments must be a list"
)

// Putting a task in a list (applyList); an Inbox, pins and My tasks are a
// signed-in user's own (inboxRefused, and an import into the Inbox).
const (
	MsgTaskNoInbox       message = "Only a signed-in user has an Inbox: name a list"
	msgTaskPrivateNotSet message = "private is not set on a task: a task is private when its list is. Give list"
	msgTaskMoveAlone     message = "A move to another space is a change of its own: move the task first, then change its comments"
	msgTaskFilesStay     message = "The task's files can't go with it to #%s: %s is in the way there. Nothing is moved"
	msgTaskFilesUnread   message = "The task's files can't all be read, so they can't go with it to #%s. Nothing is moved"
)

// A task or a list moving to another space, asked first (spaceMoveQuestion),
// as a page's move is (msgMoveAskGain and msgMoveAskSame are the page's):
// who no longer sees it and the space it leaves, who sees it for the first
// time, the space it goes to by its title, and who sees it there; what
// moves: a list, a list's tasks (Delete… into a list of another space);
// whom what moves is given to who only reads where it goes, so it counts
// as no one's there (AssigneeGone).
const (
	msgSpaceMoveLose      message = "%s will no longer see %s, moved out of %s: in %s, %s it."
	msgSpaceMoveBoth      message = "%s will no longer see %s, moved out of %s, and %s will: in %s, %s it."
	msgSpaceMoveReadsOnly message = "In %s, %s can only read: tasks given to them will count as no one's."
	msgListQuoted         message = "the list “%s”"
	msgListTasksQuoted    message = "every task of “%s”"
)

// Giving a task to someone (applyAssignee).
const (
	msgTaskNamelessAssigns    message = "Only a signed-in user gives a task to someone"
	msgTaskPrivateNotGiven    message = "A private task is yours: to give it to %s, put it in a shared list in the same write (list; asked first, as a move to another space is)"
	MsgTaskAssigneeNotInGroup message = "%s isn't in the space %s: a task of its list #%s is given to one of its members"
	MsgTaskAssigneeReads      message = "%s only reads the space %s: a task of its list #%s is given to one who writes there"
)

// Following a task (applyFollow).
const (
	msgTaskNamelessFollows    message = "Only a signed-in user follows a task"
	msgTaskPrivateNotFollowed message = "A private task is yours alone: there is no one else's news to follow. Put it in a shared list first (list)"
)

// Tagging tasks (TagTasks).
const (
	msgTaskTagsMissing message = "Give task ids and tags to add or remove"
)

// Undoing changes of tasks (tasksOfCommit, taskUndoPlan, taskUndoLocked,
// mayUndoTask); the task as an undo names it (tasklogic.TaskUndo.Title): its title
// in quotes, or none.
const (
	msgUndoTaskHistoryUnreadable message = "Change %s: its tasks can't be read from the history."
	msgUndoTaskTooFarBack        message = "Change %s is too far back to undo together with later changes of its tasks: undo it on its own."
	msgUndoTaskChangedBetween    message = "The task %s was changed between these changes: undoing them would take that along."
	msgUndoTaskChangedSince      message = "The task %s was changed again since: undoing would take that along."
	msgUndoTaskWouldDelete       message = "The change made the task %s, and undoing it would delete it: only who made a task, or its space's owners, delete it."
	msgUndoTaskListGone          message = "The task %s was in the list #%s, which isn't there any more: undoing would leave it in none."
	msgUndoTaskNoList            message = "The task %s was in no list: a shared task is always in one, and Undo doesn't put it back so."
	msgUndoTaskUnshare           message = "The change shared the task %s: a shared task stays shared, others have seen it, and Undo doesn't make it private again."
	msgUndoTaskOtherSpace        message = "The task %s was in another space: move it back instead, which asks first."
)

// Changing someone else's comment (ErrNotYourComment).
const (
	msgTaskCommentNotYours message = "Only its author changes a comment, and only they or its space's owners remove it"
)
