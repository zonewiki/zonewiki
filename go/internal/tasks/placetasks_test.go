package tasks

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// Moves in the manual order are one commit; one of a task that isn't there
// changes nothing, and in a space its user only reads they are refused.
func TestPlaceTasksMovesInOneCommit(t *testing.T) {
	attic := taskmodel.SpaceOwner("attic")
	cn := sameIDWiki(t, nil)
	num := func(n float64) *float64 { return &n }
	ids := map[string]string{}
	var held []*access.Task
	for i, title := range []string{"One", "Two", "Three"} {
		ids[title] = "0a1b2c3d-0000-4000-8000-00000000010" + string(rune('0'+i))
		held = append(held, &access.Task{ID: ids[title], Title: title, Owner: attic, SortOrder: num(float64(i + 1))})
	}
	storeTasksByHand(t, cn, cn.TaskFiles.OpenPath(attic), held...)
	order := func() string {
		open, _, err := cn.TaskFiles.OwnerTasksStrict(attic)
		if err != nil {
			t.Fatal(err)
		}
		slices.SortStableFunc(open, tasksyntax.ByPlace)
		var titles []string
		for _, x := range open {
			titles = append(titles, x.Title)
		}
		return strings.Join(titles, " ")
	}
	commits := changeTaskCommits(cn)
	moves := []tasksyntax.TaskMove{{ID: ids["Three"], Before: ids["One"]}, {ID: ids["One"], After: ids["Two"]}, {ID: "gone", After: ids["One"]}}
	if err := cn.PlaceTasks(access.AsUser("alice"), moves); err == nil || order() != "One Two Three" || len(*commits) != 0 {
		t.Errorf("alice, who only reads: %v, %s, %q", err, order(), *commits)
	}
	if err := cn.PlaceTasks(access.AsUser("bob"), moves); err != nil || order() != "Three Two One" {
		t.Errorf("bob: %v, %s", err, order())
	}
	if want := []string{"Reorder tasks"}; !reflect.DeepEqual(*commits, want) {
		t.Errorf("commits %q, want %q", *commits, want)
	}
}
