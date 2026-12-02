// The addresses of tasks and lists on the Tasks page: a task's
// (taskHref; taskLink for a task as it is now) and a list's (listHref),
// which a page's render, the views, the changes and the MCP tools' answers
// all give. A TaskLink is turned into a task (taskLinkObj) for the list its
// address names.
package main

import (
	"net/url"
	"strings"
)

// taskLinkObj is a TaskLink as a task, for taskList.
func taskLinkObj(t TaskLink) *Task {
	return &Task{ID: t.ID, Title: t.Title, List: t.List, Owner: t.Owner}
}

// taskHref: the link that opens one task in the tasks on tab; year: the
// Closed year of a task in an earlier year's archive.
func taskHref(id, tab, list, year string) string {
	q := []string{"task=" + url.QueryEscape(id), "view=" + url.QueryEscape(tab)}
	if list != "" {
		q = append(q, "list="+url.QueryEscape(list))
	}
	if year != "" {
		q = append(q, "year="+url.QueryEscape(year))
	}
	return "/tasks?" + strings.Join(q, "&")
}

// taskLink: taskHref for a task as it is now: open on Open, done on
// Closed (in its year's archive for an earlier year).
func (wk *Wiki) taskLink(t *Task, list string) string {
	if t.IsOpen() {
		return taskHref(t.ID, "open", list, "")
	}
	return taskHref(t.ID, "closed", list, wk.taskFiles.PastYear(t))
}

// listHref: the Tasks page of the list the user names ref.
func listHref(ref string) string { return "/tasks?list=" + url.QueryEscape(ref) }
