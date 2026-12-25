package tasks

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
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
		key   storage.StoreKey
	}{{"bob", "garden/general", garden, "garden"}, {"alice", "general", taskmodel.SharedOwner(), "main"}} {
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
		if files := storeHeadFilesOf(t, cn, c.key); !slices.Contains(files, filepath.ToSlash(reg)) || len(files) < 2 {
			t.Errorf("%s: the commit has %v", c.ref, files)
		}
	}
	if got := cn.TaskFiles.ReadLists(garden).Lists; len(got) != 1 {
		t.Errorf("garden's lists: %+v", got)
	}
}

// storeHeadFilesOf: the wiki rels the last version of the store key's
// history changed.
func storeHeadFilesOf(t *testing.T, cn *Tasks, key storage.StoreKey) []string {
	t.Helper()
	h, err := cn.HistoryIn(key)
	if err != nil {
		t.Fatal(err)
	}
	v, err := h.Head(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	c, err := h.Change(context.Background(), v)
	if err != nil {
		t.Fatal(err)
	}
	var rels []string
	for _, f := range c.Files {
		rels = append(rels, f.Rel)
	}
	return rels
}

// A general there by a name that looks like it takes the task: none is
// made beside it.
func TestANewTaskGoesToItsSpacesLookalikeGeneral(t *testing.T) {
	t.Parallel()
	cn := newGeneralContent(t)
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), listsContentGeneralLookalike, false, false, "garden", ""); err != nil {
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
			accesstest.ByHandAt(t, cn.Access, path, "{not json")
			if broken == "unreadable" {
				storetest.OnDiskOnly(t, "a registry its mode makes unreadable (not json: the case on every store)")
				accesstest.ByHandAt(t, cn.Access, path, `{"lists": []}`)
				modetest.Unreadable(t, path)
			}
			before := len(storeSubjectsOf(t, cn, "garden"))
			if _, err := newGeneralTask(cn, access.AsUser("bob"), "Prune", "garden/general"); err == nil {
				t.Error("the task was made")
			}
			if len(cn.TaskFiles.Open(access.AsUser("bob"))) != 0 || len(storeSubjectsOf(t, cn, "garden")) != before {
				t.Error("something was written")
			}
		})
	}
}

// newGeneralNoList: err is the answer to a list no list has, ref.
func newGeneralNoList(err error, ref string) bool {
	return listsContentRefusedWith(err, refusal.RefusedInvalid) && err.Error() == shared.MsgNoList.With(ref).String()
}

// newGeneralReadOnly: the user name through a connection that only reads.
func newGeneralReadOnly(name string) access.Asker {
	a := access.AsUser(name)
	a.ReadOnly = true
	return a
}

// Only a general of a space the asker writes tasks in is made, and no
// other name: an outsider, a private space's general and another name no
// list has are told there is no list, as before; a viewer is told they
// don't write there. Nothing is written for any of them.
func TestANewTaskMakesNoOtherList(t *testing.T) {
	t.Parallel()
	cn := newGeneralContent(t)
	storetest.GitOn(t, cn.Store, "ops", "dev", "~/bob/home") // each a repository to ask
	before := headSHA(t, cn, "garden", "ops", "dev", "~/bob/home")
	for _, c := range []struct{ user, ref string }{
		{"frank", "garden/general"}, {"bob", "garden/plans"}, {"bob", "private/general"},
		{"bob", "dev/general"}, {"frank", "nowhere/general"},
	} {
		if _, err := newGeneralTask(cn, access.AsUser(c.user), "Weed", c.ref); !newGeneralNoList(err, c.ref) {
			t.Errorf("%s's task in %s: %v", c.user, c.ref, err)
		}
	}
	if _, err := newGeneralTask(cn, access.AsUser("vera"), "Weed", "ops/general"); err == nil || newGeneralNoList(err, "ops/general") {
		t.Errorf("vera, a viewer in ops: %v", err)
	}
	if _, err := newGeneralTask(cn, newGeneralReadOnly("bob"), "Weed", "garden/general"); err == nil {
		t.Error("bob's connection that only reads made garden's general")
	}
	for _, o := range []access.Owner{taskmodel.SpaceOwner("garden"), taskmodel.SpaceOwner("ops"), taskmodel.SpaceOwner("dev")} {
		if got := cn.TaskFiles.ReadLists(o).Lists; len(got) != 0 {
			t.Errorf("%s's lists: %+v", o, got)
		}
	}
	if after := headSHA(t, cn, "garden", "ops", "dev", "~/bob/home"); after != before {
		t.Error("something was committed")
	}
}
