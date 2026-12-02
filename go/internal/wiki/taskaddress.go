// The addresses of tasks and lists on the Tasks page: a task's
// (TaskHref; TaskLink for a task as it is now) and a list's (ListHref),
// which a page's render, the views, the changes and the MCP tools' answers
// all give. A TaskLink is turned into a task (TaskLinkObj) for the list its
// address names.

package wiki

import (
	"net/url"
	"strings"
)

// TaskLinkObj is a TaskLink as a task, for TaskListRef.
func TaskLinkObj(t TaskLink) *Task {
	return &Task{ID: t.ID, Title: t.Title, List: t.List, Owner: t.Owner}
}

// TaskHref: the link that opens one task in the tasks on tab; year: the
// Closed year of a task in an earlier year's archive.
func TaskHref(id, tab, list, year string) string {
	q := []string{"task=" + url.QueryEscape(id), "view=" + url.QueryEscape(tab)}
	if list != "" {
		q = append(q, "list="+url.QueryEscape(list))
	}
	if year != "" {
		q = append(q, "year="+url.QueryEscape(year))
	}
	return "/tasks?" + strings.Join(q, "&")
}

// TaskLink: TaskHref for a task as it is now: open on Open, done on
// Closed (in its year's archive for an earlier year).
func (wk *Wiki) TaskLink(t *Task, list string) string {
	if t.IsOpen() {
		return TaskHref(t.ID, "open", list, "")
	}
	return TaskHref(t.ID, "closed", list, wk.TaskFiles.PastYear(t))
}

// ListHref: the Tasks page of the list the user names ref.
func ListHref(ref string) string { return "/tasks?list=" + url.QueryEscape(ref) }
