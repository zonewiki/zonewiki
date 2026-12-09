package wiki

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// newGeneralWiki: opsWiki (garden alice's and bob's, dev alice's, ops
// alice's and vera's, a viewer; frank in no space) in git, for a test of
// a new task that names its space's general before there is one.
func newGeneralWiki(t *testing.T) *Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := opsWiki(t)
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	return wk
}

// newGeneralTask: user's new task titled title in the list ref.
func newGeneralTask(wk *Wiki, user access.Asker, title, ref string) (*access.Task, error) {
	data := JSONObj{}
	data.Set("title", title)
	data.Set("list", ref)
	return wk.CreateTask(user, data, "Add task "+title)
}

// newGeneralNoList: err is the answer to a list no list has, ref.
func newGeneralNoList(err error, ref string) bool {
	return refusedWith(err, refusal.RefusedInvalid) && err.Error() == MsgNoList.With(ref).String()
}

// A new task in a place's general where it has none (a space's page's
// embed names it) makes it, with no owners, in the task's commit: by a
// member who doesn't own the space too, and in the main space.
func TestANewTaskMakesItsSpacesGeneral(t *testing.T) {
	t.Parallel()
	wk := newGeneralWiki(t)
	garden := taskmodel.SpaceOwner("garden")
	for _, c := range []struct {
		user  string
		ref   string
		owner access.Owner
	}{{"bob", "garden/general", garden}, {"alice", "general", taskmodel.SharedOwner}} {
		task, err := newGeneralTask(wk, access.AsUser(c.user), "Water the beds", c.ref)
		if err != nil {
			t.Fatalf("%s's task in %s: %v", c.user, c.ref, err)
		}
		if task.List != tasksyntax.GeneralListName || task.Owner != c.owner {
			t.Errorf("%s's task is in %q of %q", c.user, task.List, task.Owner)
		}
		l, ok := wk.TaskLists(access.AsUser(c.user))[c.ref]
		if !ok || len(l.Owners) != 0 {
			t.Errorf("%s: %+v, %v", c.ref, l, ok)
		}
		if wk.CanManageList(access.AsUser(c.user), l) != (c.user == "alice" && c.owner == garden) {
			t.Errorf("%s manages %s", c.user, c.ref)
		}
		reg, err := filepath.Rel(wk.Cfg.Data, wk.TaskFiles.ListsPath(c.owner))
		if err != nil {
			t.Fatal(err)
		}
		if _, files := headCommit(t, wk); !slices.Contains(files, reg) || len(files) < 2 {
			t.Errorf("%s: the commit has %v", c.ref, files)
		}
	}
	if got := wk.TaskFiles.ReadLists(garden).Lists; len(got) != 1 {
		t.Errorf("garden's lists: %+v", got)
	}
}

// A general there by a name that looks like it takes the task: none is
// made beside it.
func TestANewTaskGoesToItsSpacesLookalikeGeneral(t *testing.T) {
	t.Parallel()
	wk := newGeneralWiki(t)
	if _, err := wk.CreateListOp(access.AsUser("alice"), generalLookalike, false, false, "garden", ""); err != nil {
		t.Fatal(err)
	}
	task, err := newGeneralTask(wk, access.AsUser("bob"), "Rake", "garden/general")
	if err != nil || task.List != generalLookalike {
		t.Fatalf("bob's task: %+v, %v", task, err)
	}
	if got := wk.TaskFiles.ReadLists(taskmodel.SpaceOwner("garden")).Lists; len(got) != 1 {
		t.Errorf("garden's lists: %+v", got)
	}
}

// Only a general of a space the asker writes tasks in is made, and no
// other name: an outsider, a private space's general and another name no
// list has are told there is no list, as before; a viewer is told they
// don't write there. Nothing is written for any of them.
func TestANewTaskMakesNoOtherList(t *testing.T) {
	t.Parallel()
	wk := newGeneralWiki(t)
	before := gitOut(wk, "rev-parse", "HEAD")
	for _, c := range []struct{ user, ref string }{
		{"frank", "garden/general"}, {"bob", "garden/plans"}, {"bob", "private/general"},
		{"bob", "dev/general"}, {"frank", "nowhere/general"},
	} {
		if _, err := newGeneralTask(wk, access.AsUser(c.user), "Weed", c.ref); !newGeneralNoList(err, c.ref) {
			t.Errorf("%s's task in %s: %v", c.user, c.ref, err)
		}
	}
	if _, err := newGeneralTask(wk, access.AsUser("vera"), "Weed", "ops/general"); err == nil || newGeneralNoList(err, "ops/general") {
		t.Errorf("vera, a viewer in ops: %v", err)
	}
	if _, err := newGeneralTask(wk, readOnly("bob"), "Weed", "garden/general"); err == nil {
		t.Error("bob's connection that only reads made garden's general")
	}
	for _, o := range []access.Owner{taskmodel.SpaceOwner("garden"), taskmodel.SpaceOwner("ops"), taskmodel.SpaceOwner("dev")} {
		if got := wk.TaskFiles.ReadLists(o).Lists; len(got) != 0 {
			t.Errorf("%s's lists: %+v", o, got)
		}
	}
	if after := gitOut(wk, "rev-parse", "HEAD"); after != before {
		t.Error("something was committed")
	}
}

// A space's registry that can't be read refuses the task that would make
// its general, before anything is written.
func TestANewTaskInAGeneralBesideABrokenRegistryIsRefused(t *testing.T) {
	t.Parallel()
	for _, broken := range []string{"not json", "unreadable"} {
		t.Run(broken, func(t *testing.T) {
			t.Parallel()
			wk := newGeneralWiki(t)
			garden := taskmodel.SpaceOwner("garden")
			path := wk.TaskFiles.ListsPath(garden)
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
				unreadable(t, path)
			}
			before := gitOut(wk, "rev-parse", "HEAD")
			if _, err := newGeneralTask(wk, access.AsUser("bob"), "Prune", "garden/general"); err == nil {
				t.Error("the task was made")
			}
			if len(wk.TaskFiles.Open(access.AsUser("bob"))) != 0 || gitOut(wk, "rev-parse", "HEAD") != before {
				t.Error("something was written")
			}
		})
	}
}

// Without users no general is made for a task: there are no spaces, and
// a list no list has is none, as before.
func TestWithoutUsersANewTaskMakesNoGeneral(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, nil)
	if _, err := newGeneralTask(wk, access.AsUser(""), "Weed", "general"); !newGeneralNoList(err, "general") {
		t.Errorf("a task in general: %v", err)
	}
}
