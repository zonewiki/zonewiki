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
		{ID: "embed", Title: "See [[task:abcd1234]]", Owner: taskmodel.SharedOwner()},
		{ID: "list", Title: "See [[tasks: list=todo]]", Owner: taskmodel.SharedOwner()},
		{ID: "abc", Description: "See [[task:abc]]", Owner: taskmodel.SharedOwner()},
	}
	from := func(t *taskmodel.Task) place.From { return place.FromOwner(place.SpaceStores, t.Owner) }
	for slug, want := range map[string][]string{"main/task-abcd1234": nil, "main/tasks-list-todo": {"list"}, "main/task-abc": {"abc"}} {
		var got []string
		for _, l := range FindTaskBacklinks(open, slug, from, embed) {
			got = append(got, l.ID)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v; want %v", slug, got, want)
		}
	}
}
