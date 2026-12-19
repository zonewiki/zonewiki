package tasks

import (
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// A leftover of a carry cut off doesn't replace what the task's space got
// since under the same name (an upload made again there): that stays, and
// the leftover goes beside it under a free name, committed there; one that
// holds the same bytes as the file there just goes.
func TestAMendKeepsTheFileInTheTasksSpace(t *testing.T) {
	storeOnDiskOnly(t, "task files of the earlier layout moved by an upgrade under git, and a carry cut off on disk")
	t.Parallel()
	cn := pastContentTaskPastWiki(t)
	if _, err := pastContentTaskPastMove(t, cn); err != nil {
		t.Fatal(err)
	}
	space := "spaces/dev/_tasks/files/t-dev/_assets/"
	if !pagefiles.Exists(filepath.Join(cn.Cfg.Data, space, "spec.txt")) {
		t.Fatal("t-dev's files aren't in dev's folder after the upgrade")
	}
	pastContentCommitFiles(t, cn, "a carry cut off, then uploaded again", map[string]string{
		layouttest.TaskUpload(layouttest.Main, "t-dev", "report.txt"): "OLD", space + "report.txt": "NEW",
		layouttest.TaskUpload(layouttest.Main, "t-dev", "spec.txt"): "spec", // as in dev's folder
	})
	cn.MendTaskFiles()
	for name, want := range map[string]string{"report.txt": "NEW", "report-2.txt": "OLD", "spec.txt": "spec"} {
		if got := fileText(t, filepath.Join(cn.Cfg.Data, space, name)); got != want {
			t.Errorf("%s in the task's space after the mend: %q, want %q", name, got, want)
		}
	}
	if pagefiles.Exists(filepath.Join(cn.Cfg.Data, space, "spec-2.txt")) || pagefiles.Exists(filepath.Join(cn.Cfg.Data, layouttest.TaskFiles(layouttest.Main, "t-dev"))) {
		t.Error("a file that holds the same bytes went beside, or the leftover is still there")
	}
	if got := pastContentGitOut(cn, "show", "HEAD:"+space+"report-2.txt"); got != "OLD" || pastContentGitOut(cn, "status", "--porcelain") != "" {
		t.Errorf("the leftover isn't committed beside the task's file: %q", got)
	}
}

// A task restored or imported (Undo of a delete, Import tasks) whose id
// has files in another space's folder than the one it goes to is skipped
// (TaskFolderElsewhere): it would take those files up. The files in its
// own space's folder it takes up, the main space's from when every task's
// files lay there too (t-gone's: the main space's now).
func TestARestoredTaskTakesUpNoFilesOfAnotherSpace(t *testing.T) {
	t.Parallel()
	var cn *Tasks
	if store.OpenerInUse() == nil { // git's: the files as the upgrade leaves them
		cn = pastContentTaskPastWiki(t)
		if _, err := pastContentTaskPastMove(t, cn); err != nil {
			t.Fatal(err)
		}
	} else {
		cn = b3cTaskFilesWiki(t)
	}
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

// A private space's task's files left in the main space's folder go to
// its folder in its user's (spaces/~/alice/journal/_tasks/files/): an
// upload there is one the file rule names, as any space's task's.
func TestAMendTakesAPrivateSpacesTaskFilesToIt(t *testing.T) {
	storeOnDiskOnly(t, "a carry of task files cut off on disk, and git's HEAD of the mend")
	t.Parallel()
	cn := spacesWiki(t)
	cn.Cfg.Caps.History = true
	cn.GitSetup()
	writeSpace(t, cn, "~alice/journal", "title = Journal\n")
	listsContentJournalList(t, cn, "todo")
	pastContentCommitFiles(t, cn, "a carry cut off", map[string]string{layouttest.TaskUpload(layouttest.Main, "j-todo", "a.txt"): "day"})
	cn.MendTaskFiles()
	own := layouttest.TaskUpload(layouttest.Own("alice", "journal"), "j-todo", "a.txt")
	if got := fileText(t, filepath.Join(cn.Cfg.Data, filepath.FromSlash(own))); got != "day" || pagefiles.Exists(filepath.Join(cn.Cfg.Data, layouttest.TaskFiles(layouttest.Main, "j-todo"))) {
		t.Errorf("the task's file in its private space: %q, or still in the main space's folder", got)
	}
	if got := pastContentGitOut(cn, "show", "HEAD:"+own); got != "day" {
		t.Errorf("the moved file isn't committed: %q", got)
	}
}
