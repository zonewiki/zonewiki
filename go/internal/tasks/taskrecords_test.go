package tasks

// Task records (taskrecords.go): what content keeps of every task.

import (
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/taskmodel"
)

// A task archived (from closed.json to closed-<month>.json) gets a new
// record pointing at its new file, whose whole task has its description:
// one kept while only its file changed would read it from the old file.
func TestAnArchivedTasksRecordFollowsItsFile(t *testing.T) {
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	milk := newTestTask(t, ph, cn, "alice", "Milk", false, "list", "shop", "description", "Oat, the barista kind")
	closeIt := jsonobj.Obj{}
	closeIt.Set("completed", true)
	if _, err := cn.UpdateTask(access.AsUser("alice"), milk.ID, closeIt, ""); err != nil {
		t.Fatal(err)
	}
	f := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "shop", "closed.json")
	closed := regexp.MustCompile(`"closed_at": *"[^"]*"`)
	text := accesstest.File(t, cn.Access, f)
	if !closed.MatchString(text) {
		t.Fatalf("no closed_at in %s", text)
	}
	accesstest.ByHandAt(t, cn.Access, f, closed.ReplaceAllString(text, `"closed_at": "2001-05-01T10:00:00"`))
	if taskRecordsByID(cn)[milk.ID] == nil {
		t.Fatal("no record before the archive")
	}
	cn.TaskFiles.ArchiveOldClosed(cn.TaskFiles.EveryOwner(), "Write", "Archive")
	r := taskRecordsByID(cn)[milk.ID]
	archive := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "shop", "closed-2001-05.json")
	if r.Path() != archive || r.WholeTask().Description == "" {
		t.Errorf("archived task's record: path %s (want %s), whole task %+v", r.Path(), archive, r.WholeTask())
	}
	// Its file no longer holding it, the record's own is given, as a copy.
	accesstest.ByHandAt(t, cn.Access, archive, "[]")
	if whole := r.WholeTask(); whole.ID != milk.ID || whole.Description != "" {
		t.Errorf("a task its file no longer holds: %+v", whole)
	} else if whole.ID = "changed"; r.Task().ID != milk.ID {
		t.Error("a write into WholeTask's reached the record")
	}
}

// WholeTaskByID gives the one task with exactly the id, whole, to who sees
// it: none by the id's start, for "" or another user's.
func TestWholeTaskByIDIsTheTaskWithThatVeryID(t *testing.T) {
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice", "bob")
	ph := sharedtest.HoldPages(t, cn)
	team := newTestTask(t, ph, cn, "alice", "Milk", false, "description", "Oat")
	own := newTestTask(t, ph, cn, "alice", "Diary", true)
	for _, id := range []string{team.ID, strings.ToUpper(team.ID)} {
		if got := cn.WholeTaskByID(access.AsUser("bob"), id); got == nil || got.ID != team.ID || got.Description != "Oat" {
			t.Errorf("%s: %+v; want the whole task", id, got)
		}
	}
	if got := cn.WholeTaskByID(access.AsUser("alice"), own.ID); got == nil {
		t.Error("alice's own: none")
	}
	for _, id := range []string{"", team.ID[:8], team.ID + "0", own.ID} {
		if got := cn.WholeTaskByID(access.AsUser("bob"), id); got != nil {
			t.Errorf("%q for bob: %+v; want none", id, got)
		}
	}
	// A task without an id (written by hand) is no one's.
	open, _ := cn.taskRecords(access.AsUser("bob"))
	accesstest.ByHandAt(t, cn.Access, open[0].Path(), `[{"title": "No id", "list": "team"}]`)
	if open, _ = cn.taskRecords(access.AsUser("bob")); len(open) != 1 || open[0].task.ID != "" {
		t.Fatalf("no record without an id: %d", len(open))
	}
	if got := cn.WholeTaskByID(access.AsUser("bob"), ""); got != nil {
		t.Errorf("of no id: %+v", got)
	}
}

// A task its file lost since the records were made is none, not its record.
func TestAWholeTaskItsFileLostIsNone(t *testing.T) {
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice")
	milk := newTestTask(t, sharedtest.HoldPages(t, cn), cn, "alice", "Milk", false)
	open, _ := cn.taskRecords(access.AsUser("alice"))
	if fullTaskOf(open, milk.ID) == nil {
		t.Fatal("none before")
	}
	accesstest.ByHandAt(t, cn.Access, open[0].Path(), "[]")
	if got := fullTaskOf(open, milk.ID); got != nil {
		t.Errorf("%+v; want none", got)
	}
}
