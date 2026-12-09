// The addresses of tasks and lists: a list's address, its name with its
// space (ListAddress: todo, recipes/todo, private/todo,
// private/journal/todo, main/todo), and
// the links of the Tasks page: a task's (TaskHref; TaskLink for a task as
// it is now) and a list's (ListHref), which a page's render, the views, the
// changes and the MCP tools' answers all give. A TaskLink is turned into a
// task (TaskLinkObj) for the list its address names.

package content

import (
	"zonewiki/internal/access"
	"zonewiki/internal/tasksyntax"
)

// TaskLink: TaskHref for a task as it is now: open on Open, done on
// Closed (in its year's archive for an earlier year).
func (cn *Content) TaskLink(t *access.Task, list string) string {
	if t.IsOpen() {
		return tasksyntax.TaskHref(t.ID, "open", list, "")
	}
	return tasksyntax.TaskHref(t.ID, "closed", list, cn.TaskFiles.PastYear(t))
}
