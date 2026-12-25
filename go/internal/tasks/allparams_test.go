package tasks

import (
	"errors"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// The settings of All tasks are in the shared registry, the main space's
// owners' to change (dana): a member is refused (alice), one outside it, a
// connection not given it and a visitor find none; so is a save from
// settings that changed since, and one of a setting All tasks doesn't have.
// Each leaves the file as it was, and a save keeps the keys nothing reads.
func TestAllTasksSettingsAreTheMainSpaceOwners(t *testing.T) {
	t.Parallel()
	cn := narrowedMain(t)
	path := cn.TaskFiles.ListsPath(taskmodel.SharedOwner())
	tabsStoreOld(t, cn, "dana", taskmodel.SharedOwner())
	dana, set := access.AsUser("dana"), map[string]string{"view": "", "group": "none"}
	was := cn.AllParams(dana).Src.Raw
	if was != "view=open" {
		t.Fatalf("as dana sees them: %q", was)
	}
	before := accesstest.File(t, cn.Access, path)
	for name, c := range map[string]struct {
		who  access.Asker
		was  string
		set  map[string]string
		kind refusal.Refusal
	}{
		"a member":            {access.AsUser("alice"), was, set, refusal.RefusedReadOnly},
		"outside main":        {access.AsUser("bob"), was, set, refusal.RefusedNotFound},
		"not given main":      {access.Asker{Name: "dana", OnlySpaces: true}, was, set, refusal.RefusedNotFound},
		"a visitor":           {access.AsUser(store.Visitor), was, set, refusal.RefusedNotFound},
		"a filter, not All's": {dana, was, map[string]string{"tag": "a"}, refusal.RefusedInvalid},
	} {
		if err := cn.SetAllParams(c.who, c.was, c.set); !listsContentRefusedWith(err, c.kind) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := cn.SetAllParams(dana, "", set); !errors.Is(err, tasksyntax.ErrEmbedChanged) {
		t.Errorf("a stale save: %v", err)
	}
	if got := accesstest.File(t, cn.Access, path); got != before {
		t.Errorf("a refused save wrote:\n%s", got)
	}
	if err := cn.SetAllParams(dana, was, set); err != nil {
		t.Fatal(err)
	}
	reg := cn.TaskFiles.ReadLists(taskmodel.SharedOwner())
	if len(reg.All) != 3 || reg.All["group"] != "none" || reg.All["labels"] != "Backlog" || reg.All["limit"] != "5" {
		t.Errorf("All tasks' after the save: %v", reg.All)
	}
	if len(reg.Mine) != 3 || reg.Mine["view"] != "open" || len(reg.Inbox) != 0 {
		t.Errorf("another view's settings changed: mine %v, inbox %v", reg.Mine, reg.Inbox)
	}
}

// Who isn't in the main space gets All tasks' defaults, not its settings;
// a value that can't be read is left out, the others stay.
func TestAllParamsOnlyToTheMainSpace(t *testing.T) {
	t.Parallel()
	cn := narrowedMain(t)
	accesstest.ByHandAt(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.SharedOwner()), `{"lists": [], "all": {"view": "Hush", "group": "week", "new": "x"}}`)
	if p := cn.AllParams(access.AsUser("alice")); p.Src == nil || p.Src.Index != -1 || p.Src.Raw != "new=x view=Hush" || p.Get("view") != "Hush" || p.Has("group") {
		t.Errorf("a member: %v %+v", p.M, p.Src)
	}
	for _, who := range []access.Asker{access.AsUser("bob"), {Name: "alice", OnlySpaces: true}, access.AsUser(store.Visitor)} {
		if p := cn.AllParams(who); p.Src == nil || p.Src.Index != -1 || p.Src.Raw != "" || p.Has("view") || p.Has("new") {
			t.Errorf("%+v: %v %+v", who, p.M, p.Src)
		}
	}
}

// A shared registry that can't be read refuses a save of All tasks'
// settings as that, not as settings that changed since, and stays.
func TestAllTasksSettingsOverAnUnreadRegistryRefused(t *testing.T) {
	t.Parallel()
	cn := narrowedMain(t)
	path, broken := cn.TaskFiles.ListsPath(taskmodel.SharedOwner()), "{nonsense"
	accesstest.ByHandAt(t, cn.Access, path, broken)
	for _, was := range []string{"", "view=open"} {
		if err := cn.SetAllParams(access.AsUser("dana"), was, map[string]string{"view": "open"}); !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("was %q: %v", was, err)
		}
	}
	if got := accesstest.File(t, cn.Access, path); got != broken {
		t.Errorf("written over:\n%s", got)
	}
}

// A save of a view's settings is one version by its user that says whose
// they are, All tasks', My tasks' or the Inbox's; one that changes nothing
// is none.
func TestAViewsSettingsAreOneVersionEach(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	accesstest.WriteSpace(t, cn.Access, place.MainSpaceFile, "members = alice:owns\n")
	alice := access.AsUser("alice")
	for _, c := range []struct {
		view, says string
		owner      access.Owner
		shown      func(access.Asker) tasksyntax.TasksParams
		save       func(access.Asker, string, map[string]string) error
	}{
		{"all", "Change the settings of All tasks", taskmodel.SharedOwner(), cn.AllParams, cn.SetAllParams},
		{"mine", "Change the settings of My tasks", taskmodel.UserOwner("alice"), cn.MineParams, cn.SetMineParams},
		{"inbox", "Change the settings of the Inbox", taskmodel.UserOwner("alice"), cn.InboxParams, cn.SetInboxParams},
	} {
		rel := accesstest.Rel(cn.Access, cn.TaskFiles.ListsPath(c.owner))
		for range 2 { // the second changes nothing
			if err := c.save(alice, c.shown(alice).Src.Raw, map[string]string{"group": "none"}); err != nil {
				t.Fatalf("%s: %v", c.view, err)
			}
		}
		if got := x1SubjectsOf(t, cn, rel); got[0] != c.says || len(got) > 1 && got[1] == c.says {
			t.Errorf("%s: %q", c.view, got)
		}
		if c.owner.Shared() {
			if got := x1HeadCommit(t, cn); got != "alice\n"+c.says {
				t.Errorf("%s: %q", c.view, got)
			}
		}
	}
}
