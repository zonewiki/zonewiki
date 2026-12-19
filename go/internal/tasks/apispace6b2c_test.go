package tasks

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/place"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// Under SpaceStores the API's task says the space its texts' links
// resolve from (place.OwnerSpace) for every task that has one: the main
// space's and a user's own too; none for an owner of no space.
func TestAnAPITaskSaysItsLinksSpace6b2c(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	cn.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev"})
	for o, want := range map[taskmodel.Owner]string{
		taskmodel.SpaceOwner("dev"):  `"space":"dev"`,
		taskmodel.SharedOwner():      `"space":"main"`,
		taskmodel.UserOwner("alice"): `"space":"~/alice/home"`,
		{}:                           "",
	} {
		b, err := APITask{Task: &access.Task{ID: "t", Title: "T", Owner: o}, Cn: cn}.MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(string(b), `"space"`); want == "" && got != 0 || want != "" && (got != 1 || !strings.Contains(string(b), want)) {
			t.Errorf("%v: %s; want %s", o, b, want)
		}
	}
}

// TasksByID names a task the user sees by its whole id, in any case: not
// by its start, not another's private one, and a closed recurring task
// as itself, not the occurrence it spawned.
func TestTasksByID6b2c(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	withUsers(t, cn, "alice", "bob")
	ph := sharedtest.HoldPages(t, cn)
	shared := newTestTask(t, ph, cn, "alice", "Sweep", false)
	mine := newTestTask(t, ph, cn, "alice", "Mine", true)
	water := newTestTask(t, ph, cn, "alice", "Water", false, "due_date", tasksyntax.IsoDay(cn.Today()), "rec_type", "weekly")
	done := jsonobj.Obj{}
	done.Set("completed", true)
	if _, err := cn.UpdateTask(access.AsUser("alice"), water.ID, done, ""); err != nil {
		t.Fatal(err)
	}
	got := cn.TasksByID(access.AsUser("bob"), []string{strings.ToUpper(shared.ID), shared.ID[:4], mine.ID, water.ID, ""})
	if len(got) != 2 || got[strings.ToLower(shared.ID)] == nil || got[water.ID] == nil || got[water.ID].ID != water.ID || got[water.ID].IsOpen() {
		t.Errorf("TasksByID = %v", got)
	}
	if got := cn.TasksByID(access.AsUser("alice"), []string{mine.ID}); got[mine.ID] == nil {
		t.Errorf("alice's own: %v", got)
	}
}

// A snapshot of a task as the API gave it under SpaceStores names its
// links' space ("main", "~/u/home"), not the space its task is in: a task
// whose list is gone goes to the main space for those, as a snapshot
// without "space" does (a user's own task where the user has no private
// folder), to the space a group's name names.
func TestASnapshotsLinksSpaceIsNoGroup6b2c(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	withUsers(t, cn, "alice")
	lists := cn.TaskLists(access.AsUser("alice"))
	for space, want := range map[string]taskmodel.Owner{
		"main": taskmodel.SharedOwner(), "~/alice/home": taskmodel.SharedOwner(), "~/alice/dev": taskmodel.SharedOwner(),
		"dev": taskmodel.SpaceOwner("dev"),
	} {
		task := &access.Task{ID: "0123abcd-0000-0000-0000-000000000002", Title: "x"}
		snap := jsonobj.Obj{}
		snap.Set("list", "gone")
		snap.Set("space", space)
		if general, err := cn.placeSnapshot(access.AsUser("alice"), task, snap, lists); err != nil || !general || task.Owner != want {
			t.Errorf("space %q: owner %q (general %v, err %v); want %q", space, task.Owner, general, err, want)
		}
	}
}

// TasksByID names no task by "" (a text with no task), not even a task
// of a hand-edited file that has no id.
func TestTasksByIDNotEmpty6b2c(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	listsContentWriteTasks(t, cn, taskmodel.SharedOwner(), &access.Task{Title: "No id"})
	if got := cn.TasksByID(access.Asker{}, []string{""}); len(got) != 0 {
		t.Errorf("TasksByID(\"\") = %v", got)
	}
}
