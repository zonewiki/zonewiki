// The catalog's texts of package tasklogic: a task request's fields, its
// position in an order, its recurrence and comments, an undo of tasks.

package tasklogic

import (
	"zonewiki/internal/said"
)

// A place in a manual order: of the tasks (movesTo) and of My tasks
// (PositionMine).
const (
	MsgPositionItself  said.Message = "A task can't be put after or before itself"
	MsgPositionUnknown said.Message = "A position is top, bottom, after or before a task"
)

// A name in quotes: a page that moves (MoveQuestion), a task an
// undo names (TaskUndo.Title).
const (
	MsgQuoted said.Message = "“%s”"
)

// Reading a write's fields (AsStr, AsBool, AsInt, AsStrList, IDList,
// ValidateDate, CommentText).
const (
	msgTaskFieldNotString  said.Message = "%s must be a string"
	msgTaskFieldNotBool    said.Message = "%s must be true or false"
	msgTaskFieldNotInteger said.Message = "%s must be an integer"
	msgTaskFieldNotStrings said.Message = "%s must be a list of strings"
	msgTaskIdsNotList      said.Message = "ids must be a list of task ids"
	msgTaskDateInvalid     said.Message = "Invalid date format, expected YYYY-MM-DD"
	msgTaskCommentEmpty    said.Message = "Comment cannot be empty"
	msgTaskCommentTooLong  said.Message = "A comment has at most %d characters, this one has %d" // commentTooLong in public/tasks-core.js says it too
)

// A change to a comment without an id, told by its time and text (TaskComment).
const (
	msgTaskCommentChanged said.Message = "This comment isn't there any more as you saw it, so nothing was changed. Load the page again to see it as it is now"
	msgTaskCommentTwice   said.Message = "This task has the same comment twice, so nothing was changed. Add a comment to the task, load the page again, then each can be changed by itself"
)

// The status a write asks for (StatusAsked).
const (
	msgTaskTwoStatuses said.Message = "completed, wont_do and skip ask for one status: send one of them"
)

const (
	msgTaskImportanceInvalid said.Message = "importance must be high, normal or low"
)

// A task's recurrence (ApplyRecurrence).
const (
	msgTaskRecIntervalTooLarge said.Message = "rec_interval must be at most %d"
	msgTaskRecurrenceNoType    said.Message = "recurrence must be null or have a type"
)

// A text changed by someone else meanwhile (TextUnchanged, CommentUnchanged). Where the task is
// edited beside the list, public/js/taskdata.js (updateTask) says discard
// instead of "close the dialog and open the task again."
const (
	msgTaskWasNotObject                   said.Message = "was must be an object"
	msgTaskTitleChangedWhileEditing       said.Message = "Someone changed this task's title while you were editing it. Copy what you wrote, close the dialog and open the task again."
	msgTaskDescriptionChangedWhileEditing said.Message = "Someone changed this task's description while you were editing it. Copy what you wrote, close the dialog and open the task again."
	msgTaskCommentChangedWhileEditing     said.Message = "Someone changed this comment while you were editing it. Copy what you wrote, close the dialog and open the task again."
)

// The undo of a closing whose task was closed anew since (UndoneClosing);
// msgUndoTaskChangedSince in package tasks says it of a change.
const (
	msgTaskClosedAnew said.Message = "The task %s was closed again since: undoing would take that along."
)

// An undo's request (TakenBack).
const (
	msgTaskUndoNotObject said.Message = "undo must be what a change's answer gave as undo"
)

// Deleting a task someone else made (ErrNotYours).
const (
	msgTaskDeleteNotYours said.Message = "Only who made a task, or its space's owners, delete it"
)

// A place in the manual order (PositionField, movesTo).
const (
	msgTaskPositionInvalid    said.Message = `position must be "top", "bottom", {"after": id} or {"before": id}`
	msgTaskPositionNotOpen    said.Message = "Only an open task has a position in the manual order"
	msgTaskPositionTargetGone said.Message = "The task to put it after or before is closed or not there: only open tasks have a position in the manual order"
	msgTaskPositionOtherSpace said.Message = "The task to put it after or before is in another space: each space has its own manual order"
)

const (
	msgUndoTaskUntitled said.Message = "“a task”"
)
