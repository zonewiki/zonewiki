package tasks

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// Where each space is a store, the API's task says the space its texts' links
// resolve from (place.OwnerSpace) for every task that has one: the main
// space's and a user's own too; none for an owner of no space. For the browser
// (Full) its name has that space, once; a file's has the id alone.
func TestAnAPITaskSaysItsLinksSpace6b2c(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	cn.SplitStores([]storage.StoreKey{"main", "dev"})
	for o, want := range map[taskmodel.Owner]string{
		taskmodel.SpaceOwner("dev"):  `"space":"dev"`,
		taskmodel.SharedOwner():      `"space":"main"`,
		taskmodel.UserOwner("alice"): `"space":"~/alice/home"`,
		{}:                           "",
	} {
		task := cn.APITaskFor(access.Asker{}, &access.Task{ID: "t", Title: "T", Owner: o})
		b, err := task.MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(string(b), `"space"`); want == "" && got != 0 || want != "" && (got != 1 || !strings.Contains(string(b), want)) {
			t.Errorf("%v: %s; want %s", o, b, want)
		}
		full, err := task.Full().MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		name := `"id":"t"`
		if space := strings.TrimPrefix(want, `"space":"`); space != "" {
			name = `"id":"t@` + space
		}
		if !strings.Contains(string(b), `"id":"t"`) || !strings.Contains(string(full), name) {
			t.Errorf("%v: %s, full %s; want %s", o, b, full, name)
		}
	}
}

// TasksByID names a task the user sees by its whole id, in any case: not
// by its start, not another's private one, and a closed recurring task
// as itself, not the occurrence it spawned.
func TestTasksByID6b2c(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice", "bob")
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

// A snapshot of a task as the API gave it in a store per space names its
// links' space: "main" is the main space's list of that name; "~/u/home"
// says nothing of whose list it was, so a shared task goes to the importer's
// Inbox, never into the main space's list, as for a space that isn't there.
func TestASnapshotsLinksSpaceIsNoGroup6b2c(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice")
	mustList(t, sharedtest.HoldPages(t, cn), cn, "alice", "shop", false)
	lists, own := cn.TaskLists(access.AsUser("alice")), taskmodel.UserOwner("alice")
	for space, want := range map[string]taskmodel.Owner{"main": taskmodel.SharedOwner(), "~/alice/home": own, "~/alice/dev": own, "dev": own} {
		task := &access.Task{ID: "0123abcd-0000-0000-0000-000000000002", Title: "x"}
		snap := jsonobj.Obj{}
		snap.Set("list", "shop")
		snap.Set("space", space)
		if diverted, err := cn.placeSnapshot(access.AsUser("alice"), task, snap, lists); err != nil || diverted != (want == own) || task.Owner != want {
			t.Errorf("space %q: owner %q (diverted %v, err %v); want %q", space, task.Owner, diverted, err, want)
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
