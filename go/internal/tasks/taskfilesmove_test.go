package tasks

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/taskmodel"
)

// A task restored or imported (Undo of a delete, Import tasks) whose id
// has files in another space's folder than the one it goes to is skipped
// (TaskFolderElsewhere): it would take those files up. The files in its
// own space's folder it takes up, the main space's from when every task's
// files lay there too (t-gone's: the main space's now).
func TestARestoredTaskTakesUpNoFilesOfAnotherSpace(t *testing.T) {
	t.Parallel()
	cn := b3cTaskFilesWiki(t)
	main, dev := taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")
	if !cn.TaskFolderElsewhere("t-dev", main) {
		t.Error("a task restored into the main space under t-dev takes up dev's files")
	}
	if !cn.TaskFolderElsewhere("t-shared", dev) {
		t.Error("a task restored into dev under t-shared takes up the main space's files")
	}
	for _, c := range []struct {
		id    string
		owner access.Owner
	}{{"t-dev", dev}, {"t-shared", main}, {"t-gone", main}, {"t-new", main}} {
		if cn.TaskFolderElsewhere(c.id, c.owner) {
			t.Errorf("a task restored into %s under %s can't take up the files in its own space's folder", c.owner, c.id)
		}
	}
}
