package wiki

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// makeGeneral: the list general of the place owner, as Zonewiki makes it
// for a task that loses its list (no one makes one by hand).
func makeGeneral(t *testing.T, wk *Wiki, owner Owner) {
	t.Helper()
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	if owner.Personal() { // one made before the name was kept
		reg := wk.TaskFiles.ReadLists(owner)
		reg.Lists = append(reg.Lists, &taskfiles.List{Name: GeneralListName, Settings: map[string]string{}})
		if _, err := wk.TaskFiles.WriteListsOf(owner, reg); err != nil {
			t.Fatal(err)
		}
		return
	}
	if _, err := wk.EnsureGeneralLocked(owner, ""); err != nil {
		t.Fatal(err)
	}
}

// A group called shared from before the name was kept (no door makes one
// now, and it stops the upgrade): no space of that name is read, so its
// general never takes shared/general, the main space's ref for a member
// with a private general.
func TestAGroupCalledSharedNeverTakesTheMainSpacesRef(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + HashPassword(name+"-pw") + "\n" + more
	}
	wk, _ := configWiki(t, user("alice", "groups = shared\n")+user("bob", ""))
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, "index.md"), []byte("# Home\n\nWelcome.\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	space := taskmodel.GroupOwner("shared")
	if _, err := wk.CreateListOp(AsUser("alice"), "plans", false, false, "shared", ""); err == nil {
		t.Error("a list made in the space shared")
	}
	for _, o := range []Owner{taskmodel.UserOwner("alice"), taskmodel.SharedOwner, space} {
		makeGeneral(t, wk, o)
	}
	lists := wk.TaskLists(AsUser("alice"))
	if l, ok := lists["shared/general"]; !ok || !l.Owner.Shared() {
		t.Errorf("shared/general is %q's", l.Owner)
	}
	if l, ok := wk.ListOnPage("general", "index", AsUser("alice"), lists); !ok || !l.Owner.Shared() {
		t.Errorf("list=general on the home page is %q's", l.Owner)
	}
	for ref, l := range lists {
		if l.Owner == space {
			t.Errorf("alice sees %q of the group shared", ref)
		}
	}
}

// A task's list is the one of its name and place: one whose list is gone
// is in none, not in its place's general.
func TestATaskOfAListGoneIsInNoList(t *testing.T) {
	wk := importOpWiki(t)
	makeGeneral(t, wk, taskmodel.SharedOwner)
	makeGeneral(t, wk, taskmodel.GroupOwner("dev"))
	for _, task := range []*Task{{ID: "x", List: "ghost", Owner: taskmodel.SharedOwner}, {ID: "y", List: "ghost", Owner: taskmodel.GroupOwner("dev")}} {
		lists := wk.TaskLists(AsUser("alice"))
		if ref := TaskListRef(task, lists); ref != "" {
			t.Errorf("a task of the list ghost of %q is in %q", task.Owner, ref)
		}
		if InScope(task, "general", lists) || InScope(task, "dev/general", lists) {
			t.Errorf("a task of the list ghost of %q is in a general's view", task.Owner)
		}
	}
}

// No one makes a list general, nor renames or shares one to it: each
// place's is made by Zonewiki, for the tasks that lose their list.
func TestNoListIsMadeGeneralByHand(t *testing.T) {
	wk := importOpWiki(t)
	mustList(t, wk, "alice", "board", false)
	mustList(t, wk, "alice", "mine", true)
	for _, c := range []struct {
		private bool
		group   string
	}{{false, ""}, {true, ""}, {false, "dev"}} {
		if _, err := wk.CreateListOp(AsUser("alice"), "General", c.private, false, c.group, ""); err == nil {
			t.Errorf("made general, private %v, in %q", c.private, c.group)
		}
	}
	for _, ref := range []string{"board", "mine"} {
		if _, err := wk.RenameListOp(AsUser("alice"), ref, GeneralListName, ""); err == nil {
			t.Errorf("%s renamed general", ref)
		}
	}
	for _, o := range []Owner{taskmodel.SharedOwner, taskmodel.UserOwner("alice"), taskmodel.GroupOwner("dev")} {
		if wk.TaskFiles.ReadLists(o).Find(GeneralListName) != nil {
			t.Errorf("%q has a general", o)
		}
	}
}
