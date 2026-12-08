// The task logic's types, package tasklogic's, under the wiki's names.

package wiki

import "zonewiki/internal/tasklogic"

type (
	// News: what someone else did on a task that a user hasn't seen,
	// package tasklogic's.
	News = tasklogic.News
	// OrderPos: a position in the manual order a write puts tasks at, package tasklogic's.
	OrderPos = tasklogic.OrderPos
	// TaskCounts: what the Tasks module links show, package tasklogic's.
	TaskCounts = tasklogic.TaskCounts
)
