package wiki

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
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
	if _, err := wk.EnsureGeneralLocked(owner); err != nil {
		t.Fatal(err)
	}
}

// A group called shared from before the name was kept (no door makes one
// now, and it stops the upgrade): no space of that name is read, so no
// list has the address shared/general, and general is the main space's.
func TestAGroupCalledSharedNeverTakesTheMainSpacesRef(t *testing.T) {
	t.Parallel()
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
	space := taskmodel.SpaceOwner("shared")
	if _, err := wk.CreateListOp(AsUser("alice"), "plans", false, false, "shared", ""); err == nil {
		t.Error("a list made in the space shared")
	}
	for _, o := range []Owner{taskmodel.UserOwner("alice"), taskmodel.SharedOwner, space} {
		makeGeneral(t, wk, o)
	}
	lists := wk.TaskLists(AsUser("alice"))
	if l, ok := lists["general"]; !ok || !l.Owner.Shared() {
		t.Errorf("general is %q's", l.Owner)
	}
	if l, ok := lists["shared/general"]; ok {
		t.Errorf("shared/general is %q's", l.Owner)
	}
	if l, ok := wk.ListOnPage("general", "index", lists); !ok || !l.Owner.Shared() {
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
	t.Parallel()
	wk := importOpWiki(t)
	makeGeneral(t, wk, taskmodel.SharedOwner)
	makeGeneral(t, wk, taskmodel.SpaceOwner("dev"))
	for _, task := range []*Task{{ID: "x", List: "ghost", Owner: taskmodel.SharedOwner}, {ID: "y", List: "ghost", Owner: taskmodel.SpaceOwner("dev")}} {
		lists := wk.TaskLists(AsUser("alice"))
		if ref := TaskListRef(task, lists); ref != "" {
			t.Errorf("a task of the list ghost of %q is in %q", task.Owner, ref)
		}
		if InScope(task, "general", lists) || InScope(task, "dev/general", lists) {
			t.Errorf("a task of the list ghost of %q is in a general's view", task.Owner)
		}
	}
}

// A pin written before a space's general was named with its space: general
// for a member of a space with one (their group's then, before the main
// space's) is that space's from the next start on; the main space's
// general, made later, takes none of it. A pin of the main space's, and of
// one's own general, stays.
func TestOldPinsOfASpacesGeneralFollowIt(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	dev := taskmodel.SpaceOwner("dev")
	makeGeneral(t, wk, dev)
	for _, who := range []string{"alice", "bob"} {
		mustList(t, wk, who, "mine", true)
	}
	pin := func(who string, refs ...string) {
		own := taskmodel.UserOwner(who)
		reg := wk.TaskFiles.ReadLists(own)
		reg.Pinned, reg.PinsSet = refs, true
		if _, err := wk.TaskFiles.WriteListsOf(own, reg); err != nil {
			t.Fatal(err)
		}
	}
	pin("alice", "private/mine", "general")
	pin("bob", "general")
	if err := wk.repinSpaceGenerals(); err != nil {
		t.Fatal(err)
	}
	if got := wk.TaskFiles.ReadLists(taskmodel.UserOwner("alice")).Pinned; !slices.Equal(got, []string{"private/mine", "dev/general"}) {
		t.Errorf("alice's pins: %v", got)
	}
	if got := wk.TaskFiles.ReadLists(taskmodel.UserOwner("bob")).Pinned; !slices.Equal(got, []string{"general"}) {
		t.Errorf("bob's pins: %v", got)
	}
	makeGeneral(t, wk, taskmodel.SharedOwner)
	if got := refsOf(wk.PinnedLists(AsUser("alice"), wk.TaskLists(AsUser("alice")))); !slices.Equal(got, []string{"private/mine", "dev/general"}) {
		t.Errorf("alice's pinned lists with the main space's general: %v", got)
	}
	// Once only: a pin of the main space's general made since stays.
	pin("alice", "general")
	wk.SetUpTasks()
	if got := wk.TaskFiles.ReadLists(taskmodel.UserOwner("alice")).Pinned; !slices.Equal(got, []string{"general"}) {
		t.Errorf("alice's pin of the main space's general: %v", got)
	}
}

// No one makes a list general, nor renames or shares one to it: each
// place's is made by Zonewiki, for the tasks that lose their list.
func TestNoListIsMadeGeneralByHand(t *testing.T) {
	t.Parallel()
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
	for _, o := range []Owner{taskmodel.SharedOwner, taskmodel.UserOwner("alice"), taskmodel.SpaceOwner("dev")} {
		if wk.TaskFiles.ReadLists(o).Find(GeneralListName) != nil {
			t.Errorf("%q has a general", o)
		}
	}
}

// With the main space's general there, a plain general names it alone, as
// it always did (a list's name was one across the spaces): a start without
// the mark (lost, or a wiki that ran Zonewiki since) leaves such a pin.
func TestAPinOfGeneralStaysWithTheMainSpacesGeneral(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	makeGeneral(t, wk, taskmodel.SpaceOwner("dev"))
	makeGeneral(t, wk, taskmodel.SharedOwner)
	mustList(t, wk, "alice", "mine", true)
	own := taskmodel.UserOwner("alice")
	reg := wk.TaskFiles.ReadLists(own)
	reg.Pinned, reg.PinsSet = []string{"general"}, true
	if _, err := wk.TaskFiles.WriteListsOf(own, reg); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(wk.spaceGeneralPinsPath()); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	wk.SetUpTasks()
	if got := wk.TaskFiles.ReadLists(own).Pinned; !slices.Equal(got, []string{"general"}) {
		t.Errorf("alice's pins: %v", got)
	}
	if !Exists(wk.spaceGeneralPinsPath()) {
		t.Error("no mark")
	}
}

// A disabled member's pin of a space's general follows it too, as their
// lists have it once they can sign in again; a disabled user outside the
// space keeps theirs.
func TestADisabledMembersPinOfASpacesGeneralFollowsIt(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	makeGeneral(t, wk, taskmodel.SpaceOwner("dev"))
	for _, who := range []string{"alice", "bob"} {
		mustList(t, wk, who, "mine", true)
		own := taskmodel.UserOwner(who)
		reg := wk.TaskFiles.ReadLists(own)
		reg.Pinned, reg.PinsSet = []string{"general"}, true
		if _, err := wk.TaskFiles.WriteListsOf(own, reg); err != nil {
			t.Fatal(err)
		}
		wk.Settings().Users[who].Disabled = true
	}
	if err := wk.repinSpaceGenerals(); err != nil {
		t.Fatal(err)
	}
	for who, want := range map[string]string{"alice": "dev/general", "bob": "general"} {
		if got := wk.TaskFiles.ReadLists(taskmodel.UserOwner(who)).Pinned; !slices.Equal(got, []string{want}) {
			t.Errorf("%s's pins: %v", who, got)
		}
	}
}

// The upgrade start of a wiki whose group had a list general and whose
// main space had none, with a shared task in no list (edited by hand):
// FileInGeneral makes the main space's general for that task, and
// alice's pin of her space's general still names hers, not the new one.
func TestAPinOfASpacesGeneralFollowsItThoughTheStartMakesTheMainOne(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	makeGeneral(t, wk, taskmodel.SpaceOwner("dev"))
	mustList(t, wk, "alice", "board", false)
	newTestTask(t, wk, "alice", "Loose", false, "list", "board")
	for _, f := range wk.TaskFiles.Files([]Owner{taskmodel.SharedOwner}) {
		tasks, err := taskfiles.ReadStrict(f.Path)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range tasks {
			x.List = ""
		}
		if err := taskfiles.Write(f.Path, tasks); err != nil {
			t.Fatal(err)
		}
	}
	own := taskmodel.UserOwner("alice")
	reg := wk.TaskFiles.ReadLists(own)
	reg.Pinned, reg.PinsSet = []string{"general"}, true
	if _, err := wk.TaskFiles.WriteListsOf(own, reg); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(wk.TasksCheckedPath())
	_ = os.Remove(wk.spaceGeneralPinsPath())
	wk.SetUpTasks()
	if got := wk.TaskFiles.ReadLists(own).Pinned; !slices.Equal(got, []string{"dev/general"}) {
		t.Errorf("alice's pin of dev's general after the upgrade start: %v", got)
	}
}

// A space's general moved to a place that has its own: the dialog's check
// refuses it as the move does, and not as lists changed since (which a
// reload wouldn't mend).
func TestAGeneralMovesNowhere(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	makeGeneral(t, wk, taskmodel.SpaceOwner("dev"))
	makeGeneral(t, wk, taskmodel.SharedOwner)
	checked := wk.CheckListPlace(AsUser("alice"), "dev/general", "")
	_, err := wk.SetListPlaceOp(AsUser("alice"), "dev/general", "", "", "")
	if err == nil || checked == nil || strings.Contains(err.Error(), "changed since") {
		t.Errorf("check: %v, move: %v", checked, err)
	}
}

// A pin of a space's general to rename in a registry that can't be read:
// no one's pins are renamed, nor is the mark written, and the next start
// tries them all again.
func TestPinsOfASpacesGeneralAreRenamedAllOrNone(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	makeGeneral(t, wk, taskmodel.SpaceOwner("dev"))
	bob := wk.Settings().Users["bob"]
	bob.Groups, bob.In = []string{"dev"}, []string{"dev"}
	for _, who := range []string{"alice", "bob"} {
		mustList(t, wk, who, "mine", true)
		own := taskmodel.UserOwner(who)
		reg := wk.TaskFiles.ReadLists(own)
		reg.Pinned, reg.PinsSet = []string{"general"}, true
		if _, err := wk.TaskFiles.WriteListsOf(own, reg); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(wk.TaskFiles.ListsPath(taskmodel.UserOwner("bob")), []byte("{not json"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := wk.repinSpaceGenerals(); err == nil {
		t.Fatal("no error for bob's registry")
	}
	if got := wk.TaskFiles.ReadLists(taskmodel.UserOwner("alice")).Pinned; !slices.Equal(got, []string{"general"}) {
		t.Errorf("alice's pins: %v", got)
	}
	if Exists(wk.spaceGeneralPinsPath()) {
		t.Error("the mark is written")
	}
}

// repinGeneralSetUp: dev and the main space with a general each, alice's
// pin of general (the main space's), and no mark: what a start then reads.
func repinGeneralSetUp(t *testing.T) (*Wiki, Owner) {
	t.Helper()
	wk := importOpWiki(t)
	makeGeneral(t, wk, taskmodel.SpaceOwner("dev"))
	makeGeneral(t, wk, taskmodel.SharedOwner)
	mustList(t, wk, "alice", "mine", true)
	own := taskmodel.UserOwner("alice")
	reg := wk.TaskFiles.ReadLists(own)
	reg.Pinned, reg.PinsSet = []string{"general"}, true
	if _, err := wk.TaskFiles.WriteListsOf(own, reg); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(wk.spaceGeneralPinsPath()); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return wk, own
}

// The main space's registry unreadable or broken at a start: it isn't read
// as a main space without general, so alice's pin of its general stays and
// no mark is written; the start after it is mended does the check.
func TestAPinOfGeneralStaysWhileTheMainRegistryCantBeRead(t *testing.T) {
	t.Parallel()
	for _, broken := range []string{"unreadable", "not json"} {
		t.Run(broken, func(t *testing.T) {
			t.Parallel()
			wk, own := repinGeneralSetUp(t)
			path := wk.TaskFiles.ListsPath(taskmodel.SharedOwner)
			good, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if broken == "unreadable" {
				unreadable(t, path)
			} else if err := os.WriteFile(path, []byte("{not json"), 0o666); err != nil {
				t.Fatal(err)
			}
			wk.SetUpTasks()
			if got := wk.TaskFiles.ReadLists(own).Pinned; !slices.Equal(got, []string{"general"}) {
				t.Errorf("alice's pins: %v", got)
			}
			if Exists(wk.spaceGeneralPinsPath()) {
				t.Error("the mark is written")
			}
			if err := os.Chmod(path, 0o666); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, good, 0o666); err != nil {
				t.Fatal(err)
			}
			wk.SetUpTasks()
			if got := wk.TaskFiles.ReadLists(own).Pinned; !slices.Equal(got, []string{"general"}) {
				t.Errorf("alice's pins once mended: %v", got)
			}
			if !Exists(wk.spaceGeneralPinsPath()) {
				t.Error("no mark once mended")
			}
		})
	}
}

// A space's registry that can't be read, with no main general: it isn't
// read as a space without general (whose members' pins would stay general
// for good), so nothing is renamed and no mark written; once mended, the
// next start renames alice's pin to dev's.
func TestASpacesBrokenRegistryLeavesThePinsForTheNextStart(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	dev := taskmodel.SpaceOwner("dev")
	makeGeneral(t, wk, dev)
	mustList(t, wk, "alice", "mine", true)
	own := taskmodel.UserOwner("alice")
	reg := wk.TaskFiles.ReadLists(own)
	reg.Pinned, reg.PinsSet = []string{"general"}, true
	if _, err := wk.TaskFiles.WriteListsOf(own, reg); err != nil {
		t.Fatal(err)
	}
	path := wk.TaskFiles.ListsPath(dev)
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := wk.repinSpaceGenerals(); err == nil {
		t.Error("no error for dev's registry")
	}
	if got := wk.TaskFiles.ReadLists(own).Pinned; !slices.Equal(got, []string{"general"}) {
		t.Errorf("alice's pins: %v", got)
	}
	if Exists(wk.spaceGeneralPinsPath()) {
		t.Error("the mark is written")
	}
	if err := os.WriteFile(path, good, 0o666); err != nil {
		t.Fatal(err)
	}
	if err := wk.repinSpaceGenerals(); err != nil {
		t.Fatal(err)
	}
	if got := wk.TaskFiles.ReadLists(own).Pinned; !slices.Equal(got, []string{"dev/general"}) {
		t.Errorf("alice's pins once mended: %v", got)
	}
}

// A start whose renaming of pins fails makes no main general for a
// shared task in no list either: that general would make the next start
// leave alice's pin of dev's general naming it. The start after the
// mend renames the pin, then files the task in the main general.
func TestAStartWhosePinsArentRenamedMakesNoMainGeneral(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	dev := taskmodel.SpaceOwner("dev")
	makeGeneral(t, wk, dev)
	mustList(t, wk, "alice", "board", false)
	newTestTask(t, wk, "alice", "Loose", false, "list", "board")
	for _, f := range wk.TaskFiles.Files([]Owner{taskmodel.SharedOwner}) {
		tasks, err := taskfiles.ReadStrict(f.Path)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range tasks {
			x.List = ""
		}
		if err := taskfiles.Write(f.Path, tasks); err != nil {
			t.Fatal(err)
		}
	}
	own := taskmodel.UserOwner("alice")
	reg := wk.TaskFiles.ReadLists(own)
	reg.Pinned, reg.PinsSet = []string{"general"}, true
	if _, err := wk.TaskFiles.WriteListsOf(own, reg); err != nil {
		t.Fatal(err)
	}
	path := wk.TaskFiles.ListsPath(dev)
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o666); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(wk.TasksCheckedPath())
	_ = os.Remove(wk.spaceGeneralPinsPath())
	wk.SetUpTasks()
	if wk.TaskFiles.ReadLists(taskmodel.SharedOwner).Find(GeneralListName) != nil {
		t.Error("the main general is made")
	}
	if err := os.WriteFile(path, good, 0o666); err != nil {
		t.Fatal(err)
	}
	wk.SetUpTasks()
	if got := wk.TaskFiles.ReadLists(own).Pinned; !slices.Equal(got, []string{"dev/general"}) {
		t.Errorf("alice's pins once mended: %v", got)
	}
	if wk.TaskFiles.ReadLists(taskmodel.SharedOwner).Find(GeneralListName) == nil {
		t.Error("no main general once mended")
	}
}

// repinPinGeneralOfAlice: dev with a general, alice's pin of general and
// no main general: a start renames it to dev's when it can read all.
func repinPinGeneralOfAlice(t *testing.T) (*Wiki, Owner) {
	t.Helper()
	wk := importOpWiki(t)
	makeGeneral(t, wk, taskmodel.SpaceOwner("dev"))
	mustList(t, wk, "alice", "mine", true)
	own := taskmodel.UserOwner("alice")
	reg := wk.TaskFiles.ReadLists(own)
	reg.Pinned, reg.PinsSet = []string{"general"}, true
	if _, err := wk.TaskFiles.WriteListsOf(own, reg); err != nil {
		t.Fatal(err)
	}
	return wk, own
}

// repinFailsThenMends: the renaming fails, leaving alice's pin and no
// mark (looked at once mended); then it renames the pin to dev's.
func repinFailsThenMends(t *testing.T, wk *Wiki, own Owner, mend func()) {
	t.Helper()
	if err := wk.repinSpaceGenerals(); err == nil {
		t.Error("no error")
	}
	mend() // first: alice's registry is in spaces/ too
	if got := wk.TaskFiles.ReadLists(own).Pinned; !slices.Equal(got, []string{"general"}) {
		t.Errorf("alice's pins: %v", got)
	}
	if Exists(wk.spaceGeneralPinsPath()) {
		t.Error("the mark is written")
	}
	if err := wk.repinSpaceGenerals(); err != nil {
		t.Fatal(err)
	}
	if got := wk.TaskFiles.ReadLists(own).Pinned; !slices.Equal(got, []string{"dev/general"}) {
		t.Errorf("alice's pins once mended: %v", got)
	}
}

// dev's own file broken: its members can't be told, which is no space
// without members (alice's pin would stay general for good).
func TestASpacesBrokenFileLeavesThePinsForTheNextStart(t *testing.T) {
	t.Parallel()
	wk, own := repinPinGeneralOfAlice(t)
	path := wk.StatePath(spaceFilesDir, "dev")
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not a setting\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	repinFailsThenMends(t, wk, own, func() {
		if err := os.WriteFile(path, good, 0o600); err != nil {
			t.Fatal(err)
		}
		wk.ReloadSettings()
	})
}

// spaces/ unreadable: no proof of no spaces.
func TestAnUnreadableSpacesFolderLeavesThePinsForTheNextStart(t *testing.T) {
	t.Parallel()
	wk, own := repinPinGeneralOfAlice(t)
	dir := filepath.Join(wk.Cfg.Data, SpacesDir)
	unreadable(t, dir)
	repinFailsThenMends(t, wk, own, func() {
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	})
}
