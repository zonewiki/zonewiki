package wiki

import (
	"os/exec"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskmodel"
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
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	return wk
}

// newGeneralTask: user's new task titled title in the list ref.
func newGeneralTask(wk *Wiki, user access.Asker, title, ref string) (*access.Task, error) {
	data := JSONObj{}
	data.Set("title", title)
	data.Set("list", ref)
	return wk.Tasks.CreateTask(user, data, "Add task "+title)
}

// newGeneralNoList: err is the answer to a list no list has, ref.
func newGeneralNoList(err error, ref string) bool {
	return refusedWith(err, refusal.RefusedInvalid) && err.Error() == MsgNoList.With(ref).String()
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
		if got := wk.Access.TaskFiles.ReadLists(o).Lists; len(got) != 0 {
			t.Errorf("%s's lists: %+v", o, got)
		}
	}
	if after := gitOut(wk, "rev-parse", "HEAD"); after != before {
		t.Error("something was committed")
	}
}

// readOnly: the user name through a connection that only reads.
func readOnly(name string) access.Asker {
	a := access.AsUser(name)
	a.ReadOnly = true
	return a
}
