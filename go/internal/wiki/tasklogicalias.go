// The task logic's types, package tasklogic's, under the wiki's names.

package wiki

import (
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasks"
)

type (
	// OrderPos: a position in the manual order a write puts tasks at, package tasklogic's.
	OrderPos = tasklogic.OrderPos
	// TaskCounts: what the Tasks module links show, package tasklogic's.
	TaskCounts = tasklogic.TaskCounts
	// TaskNames: what the tasks are called to one reader, package tasks'.
	TaskNames = tasks.TaskNames
)
