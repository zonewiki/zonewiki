// Messages of the tasks (tasks.go, tasksapi.go, taskby.go, tasksyntax.go,
// tasksembed.go), in the order of their calls.

package wiki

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

// A task embed's settings (CheckEmbedSettings, ErrEmbedChanged,
// setEmbedParamsOp).
const (
	MsgTaskEmbedNothingToChange message = "Nothing to change"
	MsgTabsBodyInvalid          message = "A set of tabs is saved as {mine: true} or {all: true}, own: true for your own, with tabs (a list of {name, filter, …}) and was_tabs, and nothing else"
)
