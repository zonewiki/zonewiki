// The task syntax's types, package tasksyntax's, under the wiki's names.

package wiki

import "zonewiki/internal/tasksyntax"

type (
	// EmbedSrc: where an embed's params are written, package tasksyntax's.
	EmbedSrc = tasksyntax.EmbedSrc
	// ListAddress: a list's address taken apart (tasksyntax.ParseListAddress),
	// package tasksyntax's.
	ListAddress = tasksyntax.ListAddress
	// ListInfo: a list as one user sees it, package tasksyntax's.
	ListInfo = tasksyntax.ListInfo
	// TaskLink: an open task that links to a page, package tasksyntax's.
	TaskLink = tasksyntax.TaskLink
	// TaskMove: a task moved in a list's order, package tasksyntax's.
	TaskMove = tasksyntax.TaskMove
	// TasksParams: an embed's key=value pairs, package tasksyntax's.
	TasksParams = tasksyntax.TasksParams
)
