package content

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// A new task in a place's general where it has none (a space's page's
// embed names it) makes it, with no owners, in the task's commit: by a
// member who doesn't own the space too, and in the main space.
func TestANewTaskMakesItsSpacesGeneral(t *testing.T) {
	t.Parallel()
	cn := newGeneralContent(t)
	garden := taskmodel.SpaceOwner("garden")
	for _, c := range []struct {
		user  string
		ref   string
		owner access.Owner
	}{{"bob", "garden/general", garden}, {"alice", "general", taskmodel.SharedOwner}} {
		task, err := newGeneralTask(cn, access.AsUser(c.user), "Water the beds", c.ref)
		if err != nil {
			t.Fatalf("%s's task in %s: %v", c.user, c.ref, err)
		}
		if task.List != tasksyntax.GeneralListName || task.Owner != c.owner {
			t.Errorf("%s's task is in %q of %q", c.user, task.List, task.Owner)
		}
		l, ok := cn.TaskLists(access.AsUser(c.user))[c.ref]
		if !ok || len(l.Owners) != 0 {
			t.Errorf("%s: %+v, %v", c.ref, l, ok)
		}
		if cn.CanManageList(access.AsUser(c.user), l) != (c.user == "alice" && c.owner == garden) {
			t.Errorf("%s manages %s", c.user, c.ref)
		}
		reg, err := filepath.Rel(cn.Cfg.Data, cn.TaskFiles.ListsPath(c.owner))
		if err != nil {
			t.Fatal(err)
		}
		if _, files := listsContentHeadCommit(t, cn); !slices.Contains(files, reg) || len(files) < 2 {
			t.Errorf("%s: the commit has %v", c.ref, files)
		}
	}
	if got := cn.TaskFiles.ReadLists(garden).Lists; len(got) != 1 {
		t.Errorf("garden's lists: %+v", got)
	}
}

// A general there by a name that looks like it takes the task: none is
// made beside it.
func TestANewTaskGoesToItsSpacesLookalikeGeneral(t *testing.T) {
	t.Parallel()
	cn := newGeneralContent(t)
	if _, err := cn.CreateListOp(access.AsUser("alice"), listsContentGeneralLookalike, false, false, "garden", ""); err != nil {
		t.Fatal(err)
	}
	task, err := newGeneralTask(cn, access.AsUser("bob"), "Rake", "garden/general")
	if err != nil || task.List != listsContentGeneralLookalike {
		t.Fatalf("bob's task: %+v, %v", task, err)
	}
	if got := cn.TaskFiles.ReadLists(taskmodel.SpaceOwner("garden")).Lists; len(got) != 1 {
		t.Errorf("garden's lists: %+v", got)
	}
}

// A space's registry that can't be read refuses the task that would make
// its general, before anything is written.
func TestANewTaskInAGeneralBesideABrokenRegistryIsRefused(t *testing.T) {
	t.Parallel()
	for _, broken := range []string{"not json", "unreadable"} {
		t.Run(broken, func(t *testing.T) {
			t.Parallel()
			cn := newGeneralContent(t)
			garden := taskmodel.SpaceOwner("garden")
			path := cn.TaskFiles.ListsPath(garden)
			if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("{not json"), 0o666); err != nil {
				t.Fatal(err)
			}
			if broken == "unreadable" {
				if err := os.WriteFile(path, []byte(`{"lists": []}`), 0o666); err != nil {
					t.Fatal(err)
				}
				listsContentUnreadable(t, path)
			}
			before := pastContentGitOut(cn, "rev-parse", "HEAD")
			if _, err := newGeneralTask(cn, access.AsUser("bob"), "Prune", "garden/general"); err == nil {
				t.Error("the task was made")
			}
			if len(cn.TaskFiles.Open(access.AsUser("bob"))) != 0 || pastContentGitOut(cn, "rev-parse", "HEAD") != before {
				t.Error("something was written")
			}
		})
	}
}
