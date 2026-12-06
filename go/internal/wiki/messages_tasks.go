// Messages of the tasks (tasks.go, tasksapi.go, taskby.go, tasksyntax.go,
// tasksembed.go), in the order of their calls.

package wiki

// Reading a write's fields (AsStr, AsBool, AsInt, AsStrList, IDList,
// validateDate, CommentText).
const (
	msgTaskFieldNotString  message = "%s must be a string"
	msgTaskFieldNotBool    message = "%s must be true or false"
	msgTaskFieldNotInteger message = "%s must be an integer"
	msgTaskFieldNotStrings message = "%s must be a list of strings"
	msgTaskIdsNotList      message = "ids must be a list of task ids"
	msgTaskDateInvalid     message = "Invalid date format, expected YYYY-MM-DD"
	msgTaskCommentEmpty    message = "Comment cannot be empty"
)

// Making a task (CreateTask).
const (
	msgTaskTitleEmpty message = "Title cannot be empty"
	msgTaskIdNotNew   message = "id must be a new task's id as Zonewiki makes them (a version 4 UUID); leave it out"
	msgTaskIdExists   message = "There is a task with this id already"
)

// Changing a task's text and order (applyText, applyOrder).
const (
	msgTaskCommentsNotList   message = "comments must be a list"
	msgTaskImportanceInvalid message = "importance must be high, normal or low"
)

// Putting a task in a list (applyList).
const (
	msgTaskPrivateNotSet message = "private is not set on a task: a task is private when its list is. Give list"
	msgTaskMoveAlone     message = "A move to another space is a change of its own: move the task first, then change its comments"
	msgTaskFilesStay     message = "The task's files can't go with it to #%s: %s is in the way there. Nothing is moved"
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

// What the space a task or a list left keeps of it (movedout.go): the
// line of an entry of Moved out, who moved what, where to only for who
// sees that space; an entry restored or taken out since; taking one out
// for good.
const (
	msgMovedTo              message = "%s moved %s to #%s"
	msgMovedOutOf           message = "%s moved %s out of this space"
	msgMovedOutNone         message = "Moved out of #%s has no such entry: it was restored or taken out since"
	msgMovedOutNotYours     message = "Only the space's owners, and who made the task, take it out of Moved out for good"
	msgMovedOutFull         message = "Nothing more can move out of this space: its Moved out keeps %d entries, the most it keeps. An owner of the space removes entries under Moved out first"
	msgMovedOutFilesMissing message = "Restored without these files, which the space's history doesn't hold as they were when it moved: %s"
)

// Giving a task to someone (applyAssignee).
const (
	msgTaskNoUsersToAssign    message = "This wiki has no users to assign a task to"
	msgTaskPrivateNotGiven    message = "A private task is yours: to give it to %s, put it in a shared list in the same write (list; asked first, as a move to another space is)"
	msgTaskAssigneeNotInGroup message = "%s isn't in the space %s: a task of its list #%s is given to one of its members"
	msgTaskAssigneeReads      message = "%s only reads the space %s: a task of its list #%s is given to one who writes there"
)

// Who a task can't be given to (NotAssignable, users.go).
const (
	msgTaskAssigneeNotUser  message = "\"%s\" is not a user of this wiki"
	msgTaskAssigneePending  message = "%s's account is waiting for an admin's approval"
	msgTaskAssigneeDisabled message = "%s's account is disabled"
	msgTaskAssigneeViewer   message = "%s is a viewer, and a viewer can't change tasks"
)

// Following a task (applyFollow).
const (
	msgTaskNoUsersToFollow    message = "This wiki has no users, so nobody follows a task"
	msgTaskPrivateNotFollowed message = "A private task is yours alone: there is no one else's news to follow. Put it in a shared list first (list)"
)

// A task's recurrence (applyRecurrence).
const (
	msgTaskRecIntervalTooLarge message = "rec_interval must be at most %d"
	msgTaskRecurrenceNoType    message = "recurrence must be null or have a type"
)

// A text changed by someone else meanwhile (textUnchanged).
const (
	msgTaskWasNotObject                   message = "was must be an object"
	msgTaskTitleChangedWhileEditing       message = "Someone changed this task's title while you were editing it. Copy what you wrote, close the dialog and open the task again."
	msgTaskDescriptionChangedWhileEditing message = "Someone changed this task's description while you were editing it. Copy what you wrote, close the dialog and open the task again."
)

// Deleting a task someone else made (errNotYours).
const (
	msgTaskDeleteNotYours message = "Only who made a task, or its space's owners, delete it"
)

// Tagging tasks (TagTasks).
const (
	msgTaskTagsMissing message = "Give task ids and tags to add or remove"
)

// A place in the manual order (positionField, movesTo).
const (
	msgTaskPositionInvalid    message = `position must be "top", "bottom", {"after": id} or {"before": id}`
	msgTaskPositionNotOpen    message = "Only an open task has a position in the manual order"
	msgTaskPositionTargetGone message = "The task to put it after or before is closed or not there: only open tasks have a position in the manual order"
	msgTaskPositionOtherSpace message = "The task to put it after or before is in another space: each space has its own manual order"
)

// Undoing changes of tasks (tasksOfCommit, taskUndoPlan, taskUndoLocked,
// mayUndoTask); the task as an undo names it (taskUndo.title): its title
// in quotes, or none.
const (
	msgUndoTaskUntitled          message = "“a task”"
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

// A request's body in the tasks API (jsonObject).
const (
	MsgTaskBodyTooLarge  message = "Too large: at most %d MB"
	MsgTaskBodyNotObject message = "Request body must be a JSON object"
)

// The tasks API's arguments (apiClosed, apiToggleCheck, apiBatchTag,
// yearArg, apiBatchDelete, apiRestore).
const (
	MsgTaskLimitInvalid       message = "limit must be a number from 1"
	MsgTaskIdxNegative        message = "idx must not be negative"
	MsgTaskTagChangesNotLists message = "add/remove must be lists of strings"
	MsgTaskYearInvalid        message = "year must be YYYY"
	MsgTaskBadRequest         message = "Bad Request"
)

// Importing tasks (notExport, importAsked, the import's list).
const (
	MsgTaskNotExport     message = "Not a file of tasks exported from Zonewiki"
	MsgTaskImportTooMany message = "Too many tasks: at most %d in one import"
)

// Changing many tasks at once (apiBatchComplete, apiReorder,
// apiBatchUpdate).
const (
	MsgTaskWontDoNotCompleted message = "wont_do closes tasks; it can't come with completed false"
	MsgTaskMovesInvalid       message = "moves must be a list of {id, after, before}, one for each task moved"
	MsgTaskBatchNotObjects    message = "tasks must be a list of objects with an id"
	MsgTaskBatchNoStatus      message = "batch-update changes fields, not status"
	MsgTaskBatchTwice         message = "batch-update names each task once: put a task's changes in one entry (a move to another space is a change of its own)"
)

// Changing someone else's comment (ErrNotYourComment).
const (
	msgTaskCommentNotYours message = "Only its author changes a comment, and only they or its space's owners remove it"
)

// A task embed's settings (CheckEmbedSettings, ErrEmbedChanged,
// setEmbedParamsOp).
const (
	msgTaskEmbedValueInvalid    message = "Not a value for %s: %q"
	msgTaskEmbedNotSetting      message = "Not a setting: %q"
	msgTaskEmbedLimitInvalid    message = "The limit is a number from 1 to 99"
	msgTaskEmbedHomeInvalid     message = "home is off (the list's tasks are left out of My tasks) or not set"
	msgTaskEmbedAssigneeInvalid message = "Not a value for assignee: user names, me or none, as a|b (either) or -a (not theirs)"
	msgTaskEmbedPageChanged     message = "The page has changed since. Reload it and try again."
	MsgTaskEmbedNothingToChange message = "Nothing to change"
	MsgAllTasksNotOwner         message = "The settings of All tasks are changed by the owners of the main space"
)
