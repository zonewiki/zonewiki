package tasks

// Task records (taskrecords.go): what content keeps of every task.

import (
	"regexp"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/taskmodel"
)

// A task archived (from closed.json to closed-<month>.json) gets a new
// record pointing at its new file, whose whole task has its description:
// one kept while only its file changed would read it from the old file.
func TestAnArchivedTasksRecordFollowsItsFile(t *testing.T) {
	cn := testTasks(t, nil)
	withUsers(t, cn, "alice")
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
	text := storeFile(t, cn, f)
	if !closed.MatchString(text) {
		t.Fatalf("no closed_at in %s", text)
	}
	storeByHandAt(t, cn, f, closed.ReplaceAllString(text, `"closed_at": "2001-05-01T10:00:00"`))
	if taskRecordsByID(cn)[milk.ID] == nil {
		t.Fatal("no record before the archive")
	}
	cn.TaskFiles.ArchiveOldClosed(cn.TaskFiles.EveryOwner(), "Write", "Archive")
	r := taskRecordsByID(cn)[milk.ID]
	archive := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "shop", "closed-2001-05.json")
	if r.Path != archive || r.WholeTask().Description == "" {
		t.Errorf("archived task's record: path %s (want %s), whole task %+v", r.Path, archive, r.WholeTask())
	}
}
