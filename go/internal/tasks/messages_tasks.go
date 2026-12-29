// Messages of the tasks (tasks.go, taskfields.go, taskbatch.go, taskundo.go,
// tasksapi.go, taskimport.go, taskby.go, tasksyntax.go, tasksembed.go), in
// the order of their calls.

package tasks

// Making a task (CreateTask).
const (
	msgTaskTitleEmpty message = "Title cannot be empty"
	msgTaskIdNotNew   message = "id must be a new task's id as Zonewiki makes them (a version 4 UUID); leave it out"
	msgTaskIdExists   message = "There is a task with this id already"
)

// Changing fields of several tasks (ChangeTasks).
const (
	msgTaskBatchNoStatus message = "batch-update changes fields, not status"
	msgTaskBatchOneOnly  message = "batch-update takes no position and no seen: send them in the task's own update (PUT /api/tasks/<id>)"
	msgTaskBatchTwice    message = "batch-update names each task once: put a task's changes in one entry (a move to another space is a change of its own)"
)

// A task's comments, which no write sets whole (applyText), and the undo of a
// delete that Zonewiki doesn't remember (takenBack).
const (
	msgTaskCommentsNotSet message = "comments are not set on a task: add, change or delete one by itself. To undo a delete, load the page again first"
	msgTaskCommentNotBack message = "The comment can't be put back: only who deleted it can, and only for a while"
)

// Closing a closed task another way (closedOtherwise).
const (
	msgTaskAlreadyDone   message = "The task is already done: reopen it first"
	msgTaskAlreadyWontDo message = "The task is already closed as won't do: reopen it first"
)

// Ticking a checkbox of a task's notes (ToggleNoteCheck).
const msgTaskCheckGone message = "The task's notes changed, so nothing was ticked. Look at them again, then tick."

// Putting a task in a list (applyList); an Inbox, pins and My tasks are a
// signed-in user's own (inboxRefused, and an import into the Inbox).
const (
	MsgTaskNoInbox       message = "Only a signed-in user has an Inbox: name a list"
	msgTaskPrivateNotSet message = "private is not set on a task: a task is private when its list is. Give list"
	msgTaskFilesStay     message = "The task's files can't go with it to #%s: something is in the way in %s. Nothing is moved"
	msgTaskFilesUnread   message = "The task's files can't all be read, so they can't go with it to #%s. Nothing is moved"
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
	msgTaskNamelessFollows message = "Only a signed-in user follows a task"
	// msgTaskFollowNotKept, msgTaskUnreadNotKept: a write whose task is
	// saved, but not what it says of the user alone (Own); said too where
	// the write said nothing else.
	msgTaskFollowNotKept      message = "Whether you follow the task wasn't kept: the file this wiki keeps it in couldn't be read, or couldn't be saved. Anything else you changed is saved. Tell whoever runs this wiki: its log says why."
	msgTaskUnreadNotKept      message = "That the task is unread wasn't kept: the file this wiki keeps it in couldn't be read, or couldn't be saved. Anything else you changed is saved. Tell whoever runs this wiki: its log says why."
	msgTaskPrivateNotFollowed message = "A private task is yours alone: there is no one else's news to follow. Put it in a shared list first (list)"
)

// Tagging tasks (TagTasks).
const (
	msgTaskTagsMissing message = "Give task ids and tags to add or remove"
)

// Undoing changes of tasks (TasksOfCommit, TaskUndoPlan, TaskUndoLocked,
// MayUndoTask); the task as an undo names it (tasklogic.TaskUndo.Title): its title
// in quotes, or none.
const (
	msgUndoTaskHistoryUnreadable message = "Change %s: its tasks can't be read from the history."
	msgUndoTaskUnnamed           message = "Change %s changed tasks that have no id, so Zonewiki can't tell which is which: undoing it could put back the wrong one."
	msgUndoTaskDoubled           message = "Change %s changed a task that was there twice, each copy another, so Zonewiki can't tell which is which: undoing it could put back the wrong one."
	msgUndoTaskTooFarBack        message = "Change %s is too far back to undo together with later changes of its tasks: undo it on its own."
	msgUndoTaskChangedBetween    message = "The task %s was changed between these changes: undoing them would take that along."
	msgUndoTaskChangedSince      message = "The task %s was changed again since: undoing would take that along."
	msgUndoTaskWouldDelete       message = "The change made the task %s, and undoing it would delete it: only who made a task, or its space's owners, delete it."
	msgUndoTaskListGone          message = "The task %s was in the list #%s, which isn't there any more: undoing would leave it in none."
	msgUndoTaskNoList            message = "The task %s was in no list: a shared task is always in one, and Undo doesn't put it back so. Put back by hand what the change shows as removed."
	msgUndoTaskUnshare           message = "The change shared the task %s: a shared task stays shared, others have seen it, and Undo doesn't make it private again."
	msgUndoListsUnreadable       message = "Change %s: its lists can't be read from the history."
	msgUndoListsMore             message = "Change %s changed more of the lists than a tag's name in filter tabs and settings for new tasks, which Undo doesn't put back."
	msgUndoSettingsBetween       message = "A filter tab or a setting for new tasks was changed between these changes: undoing them would take that along."
	msgUndoSettingsSince         message = "A filter tab or a setting for new tasks can't be put back: it was changed again since, is gone, or isn't yours to change. A change is undone whole or not at all."
	msgUndoTaskOtherSpace        message = "The task %s was in another space: move it back instead, which asks first."
)

// Changing someone else's comment (errNotYourComment).
const (
	msgTaskCommentNotYours message = "Only its author changes a comment, and only they or its space's owners remove it"
)

// Deleting by an id that is there twice (whichTask).
const (
	msgTaskDeleteWhich message = "There is more than one task of this id, each in a space of its own: %s. Nothing was deleted. Reload the page, or name the one to delete."
)

// Importing tasks (notExport, importAsked, the import's list).
const (
	msgTaskNotExport     message = "Not a file of tasks exported from Zonewiki"
	msgTaskImportTooMany message = "Too many tasks: at most %d in one import"
)
