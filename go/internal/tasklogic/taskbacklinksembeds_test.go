package tasklogic

import (
	"slices"
	"testing"

	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// A wikilink the embed check takes ([[task:<id>]], as the pages' kinds
// say of a task's text) names no page, so the task is no backlink of the
// page its words slug to; [[tasks: …]] and [[task:abc]], which it
// doesn't take, link their pages.
func TestFindTaskBacklinksLeaveTaskEmbeds(t *testing.T) {
	t.Parallel()
	embed := func(l string) bool { return tasksyntax.TaskRefRE.FindString(l) == l }
	open := []*taskmodel.Task{
		{ID: "embed", Title: "See [[task:abcd1234]]"},
		{ID: "list", Title: "See [[tasks: list=todo]]"},
		{ID: "abc", Description: "See [[task:abc]]"},
	}
	oneStore := func(t *taskmodel.Task) place.From { return place.FromOwner(place.OneStore, t.Owner) }
	for slug, want := range map[string][]string{"task-abcd1234": nil, "tasks-list-todo": {"list"}, "task-abc": {"abc"}} {
		var got []string
		for _, l := range FindTaskBacklinks(open, slug, oneStore, embed) {
			got = append(got, l.ID)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v; want %v", slug, got, want)
		}
	}
}
