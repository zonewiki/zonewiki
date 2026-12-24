package tasks

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// A group called shared from before the name was kept (no door makes one
// now, and it stops the upgrade): no space of that name is read, so no
// list has the address shared/general, and general is the main space's.
func TestAGroupCalledSharedNeverTakesTheMainSpacesRef(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	cn, _ := configContent(t, user("alice", "groups = shared\n")+user("bob", ""))
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "main", "index.md"), []byte("# Home\n\nWelcome.\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	storetest.GitOn(t, cn.Store, "~/alice/home")
	space := taskmodel.SpaceOwner("shared")
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "plans", false, false, "shared", ""); err == nil {
		t.Error("a list made in the space shared")
	}
	// On a repository per space the group shared has no store, so no general
	// of its own can be there to take the main space's ref.
	for _, o := range []access.Owner{taskmodel.UserOwner("alice"), taskmodel.SharedOwner()} {
		listsContentMakeGeneral(t, cn, o)
	}
	lists := cn.TaskLists(access.AsUser("alice"))
	if l, ok := lists["general"]; !ok || !l.Owner.Shared() {
		t.Errorf("general is %q's", l.Owner)
	}
	if l, ok := lists["shared/general"]; ok {
		t.Errorf("shared/general is %q's", l.Owner)
	}
	if l, ok := cn.ListOnPage("general", "main/index", lists); !ok || !l.Owner.Shared() {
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
	cn := importOpContent(t)
	listsContentMakeGeneral(t, cn, taskmodel.SharedOwner())
	listsContentMakeGeneral(t, cn, taskmodel.SpaceOwner("dev"))
	for _, task := range []*access.Task{{ID: "x", List: "ghost", Owner: taskmodel.SharedOwner()}, {ID: "y", List: "ghost", Owner: taskmodel.SpaceOwner("dev")}} {
		lists := cn.TaskLists(access.AsUser("alice"))
		if ref := tasksyntax.TaskListRef(task, lists); ref != "" {
			t.Errorf("a task of the list ghost of %q is in %q", task.Owner, ref)
		}
		if tasksyntax.InScope(task, "general", lists, taskmodel.SharedOwner()) || tasksyntax.InScope(task, "dev/general", lists, taskmodel.SharedOwner()) {
			t.Errorf("a task of the list ghost of %q is in a general's view", task.Owner)
		}
	}
}

// A pin of general is the main space's: a start renames none to a space's
// general, the main space without one too. A mark an earlier Zonewiki left
// (.zone/space-general-pins) is read by no one and left as it is.
func TestAStartLeavesAPinOfGeneralAlone(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	listsContentMakeGeneral(t, cn, taskmodel.SpaceOwner("dev"))
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "todo", true)
	own := taskmodel.UserOwner("alice")
	reg := cn.TaskFiles.ReadLists(own)
	reg.Pinned, reg.PinsSet = []string{"general"}, true
	if _, err := storetest.PendingListsLanded(cn.TaskFiles, own, reg); err != nil {
		t.Fatal(err)
	}
	stale := cn.StatePath("space-general-pins")
	if err := os.Remove(stale); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	cn.SetUpTasks()
	if got := cn.TaskFiles.ReadLists(own).Pinned; !slices.Equal(got, []string{"general"}) {
		t.Errorf("alice's pins: %v", got)
	}
	if pagefiles.Exists(stale) {
		t.Error("a start wrote the mark")
	}
	if err := os.WriteFile(stale, []byte("left\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	cn.SetUpTasks()
	if got := cn.TaskFiles.ReadLists(own).Pinned; !slices.Equal(got, []string{"general"}) {
		t.Errorf("alice's pins with the mark: %v", got)
	}
	if b, err := os.ReadFile(stale); err != nil || string(b) != "left\n" {
		t.Errorf("the mark: %q, %v", b, err)
	}
}

// Only a space's owners make a list called general there, or rename one
// to it and away; a member's is refused, the dialog's check says so too.
// A general made or renamed so is its space's owners' to manage
// (tasksyntax.ListInfoOf), not the maker's.
func TestOnlyItsSpacesOwnersMakeAGeneral(t *testing.T) {
	t.Parallel()
	cn := listsContentOpsWiki(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	garden := taskmodel.SpaceOwner("garden")
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, bob, tasksyntax.GeneralListName, false, false, "garden", ""); !listsContentGeneralNameRefusal(err, tasksyntax.GeneralListName, garden) {
		t.Errorf("bob, who writes in garden, made its general: %v", err)
	}
	if err := cn.CheckNewList(bob, tasksyntax.GeneralListName, false, "garden"); !listsContentGeneralNameRefusal(err, tasksyntax.GeneralListName, garden) {
		t.Errorf("New list…'s check of bob's general in garden: %v", err)
	}
	if _, _, _, ok := cn.NewListAt(bob, "general", layouttest.Space("garden", "beds.md")); ok {
		t.Error("Create the list offered bob garden's general")
	}
	if _, err := cn.CreateListOp(ph, alice, tasksyntax.GeneralListName, false, false, "garden", ""); err != nil {
		t.Fatalf("alice's general in garden: %v", err)
	}
	if _, err := cn.RenameListOp(ph, bob, "garden/general", "todo", ""); !listsContentRefusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("bob renamed garden's general, its owners' to manage: %v", err)
	}
	if _, err := cn.CreateListOp(ph, alice, listsContentGeneralLookalike, false, false, "garden", ""); !listsContentRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("a second general in garden: %v", err)
	}
	if _, err := cn.RenameListOp(ph, alice, "garden/general", "chores", ""); err != nil {
		t.Fatalf("garden's general renamed by its owner: %v", err)
	}
	if _, err := cn.RenameListOp(ph, alice, "garden/chores", listsContentGeneralLookalike, ""); err != nil {
		t.Fatalf("renamed to General: %v", err)
	}
	mustList(t, ph, cn, "alice", "todo", true)
	if _, err := cn.RenameListOp(ph, alice, "private/todo", tasksyntax.GeneralListName, ""); err != nil {
		t.Errorf("her private list renamed general: %v", err)
	}
	if got := cn.TaskFiles.ReadLists(taskmodel.SpaceOwner("garden")).Lists; len(got) != 1 || got[0].Name != listsContentGeneralLookalike {
		t.Errorf("garden's lists: %+v", got)
	}
}

// Renaming a general away writes its owners as none, so that owners an
// older Zonewiki left in its entry (read as none while it is general)
// don't come to manage it under its new name.
func TestRenamingAGeneralAwayDropsTheOwnersItsEntryKept(t *testing.T) {
	t.Parallel()
	cn := listsContentOpsWiki(t)
	garden := taskmodel.SpaceOwner("garden")
	cn.TaskFiles.Lock()
	reg := cn.TaskFiles.ReadLists(garden)
	l := &taskfiles.List{Name: tasksyntax.GeneralListName, Settings: map[string]string{}}
	l.SetOwners([]string{"bob"})
	reg.Lists = append(reg.Lists, l)
	_, err := storetest.PendingListsLanded(cn.TaskFiles, garden, reg)
	cn.TaskFiles.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if got := cn.TaskLists(access.AsUser("bob"))["garden/general"].Owners; len(got) != 0 {
		t.Fatalf("garden's general read with owners %v", got)
	}
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.RenameListOp(ph, access.AsUser("alice"), "garden/general", "chores", ""); err != nil {
		t.Fatal(err)
	}
	if got := cn.TaskFiles.ReadLists(garden).Find("chores"); got == nil || len(got.Owners()) != 0 {
		t.Errorf("chores' entry: %+v", got)
	}
	if _, err := cn.RenameListOp(ph, access.AsUser("bob"), "garden/chores", "jobs", ""); !listsContentRefusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("bob, the old entry's owner, renamed it: %v", err)
	}
}

// A general moves to another place, and a private one is made shared,
// only into a place whose owner moves or shares it: alice, who owns
// garden and orchard and writes in the main space (dana's), moves
// garden's general to orchard, not to the main space; bob makes his own
// list general and may not share it with garden, where he writes. Where
// a list of that place has a name that looks the same, that is said
// first.
func TestAGeneralMovesAndIsSharedOnlyByItsPlacesOwners(t *testing.T) {
	t.Parallel()
	cn := listsContentOpsWiki(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	writeSpace(t, cn, "orchard", "title = The orchard\nmembers = alice:owns, bob:writes\n")
	storetest.GitOn(t, cn.Store) // a move between spaces kept apart needs their history
	listsContentMakeGeneral(t, cn, taskmodel.SpaceOwner("garden"))
	ph := sharedtest.HoldPages(t, cn)
	move := func(to string) error {
		return listsContentOrdinaryGeneralYes(t, func(yes string) error {
			_, err := cn.SetListPlaceOp(ph, alice, "garden/general", to, yes, "")
			return err
		})
	}
	if err := cn.CheckListPlace(alice, "garden/general", ""); !listsContentGeneralMoveRefusal(err, tasksyntax.GeneralListName, taskmodel.SharedOwner()) {
		t.Errorf("the dialog's check of garden's general to the main space: %v", err)
	}
	if err := move(""); !listsContentGeneralMoveRefusal(err, tasksyntax.GeneralListName, taskmodel.SharedOwner()) {
		t.Errorf("garden's general to the main space, not alice's: %v", err)
	}
	listsContentMakeGeneral(t, cn, taskmodel.SharedOwner())
	if err := move(""); err == nil || err.Error() != MsgListPlaceTaken.With(tasksyntax.GeneralListName, tasksyntax.PlaceWords(taskmodel.SharedOwner())).String() {
		t.Errorf("garden's general to the main space, which has one: %v", err)
	}
	if err := move("orchard"); err != nil {
		t.Fatalf("garden's general to orchard, alice's: %v", err)
	}
	mustList(t, ph, cn, "bob", "todo", true)
	if _, err := cn.RenameListOp(ph, bob, "private/todo", tasksyntax.GeneralListName, ""); err != nil {
		t.Fatalf("bob's own list renamed general: %v", err)
	}
	garden := taskmodel.SpaceOwner("garden")
	if err := cn.CheckShareList(bob, "private/general", "garden"); !listsContentGeneralMoveRefusal(err, tasksyntax.GeneralListName, garden) {
		t.Errorf("the dialog's check of bob's general shared with garden: %v", err)
	}
	if err := listsContentOrdinaryGeneralYes(t, func(yes string) error {
		_, err := cn.ShareListOp(ph, bob, "private/general", "garden", yes, "")
		return err
	}); !listsContentGeneralMoveRefusal(err, tasksyntax.GeneralListName, garden) {
		t.Errorf("bob's general shared with garden: %v", err)
	}
	mustList(t, ph, cn, "alice", "todo", true)
	if _, err := cn.RenameListOp(ph, alice, "private/todo", listsContentGeneralLookalike, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.ShareListOp(ph, alice, "private/"+listsContentGeneralLookalike, "", "", ""); !listsContentRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("her General made shared beside the main space's general: %v", err)
	}
	if err := listsContentOrdinaryGeneralYes(t, func(yes string) error {
		_, err := cn.ShareListOp(ph, alice, "private/"+listsContentGeneralLookalike, "garden", yes, "")
		return err
	}); err != nil {
		t.Errorf("her General made shared with garden, which has none now: %v", err)
	}
	if cn.TaskFiles.ReadLists(taskmodel.SpaceOwner("orchard")).Find(tasksyntax.GeneralListName) == nil || cn.TaskFiles.ReadLists(garden).Find(listsContentGeneralLookalike) == nil {
		t.Error("the lists aren't where they went")
	}
	if cn.TaskFiles.ReadLists(taskmodel.UserOwner("bob")).Find(tasksyntax.GeneralListName) == nil {
		t.Error("bob's general isn't his own still")
	}
}

// Where a shared task that loses its list goes, a list of its place whose
// name looks like general takes it: none is made beside it. Deleting that
// list with tasks and no list named is refused, as general's is.
func TestATaskThatLosesItsListGoesToALookalikeGeneral(t *testing.T) {
	t.Parallel()
	cn := listsContentOpsWiki(t)
	alice := access.AsUser("alice")
	garden := taskmodel.SpaceOwner("garden")
	ph := sharedtest.HoldPages(t, cn)
	for _, l := range []string{listsContentGeneralLookalike, "beds"} {
		if _, err := cn.CreateListOp(ph, alice, l, false, false, "garden", ""); err != nil {
			t.Fatal(err)
		}
	}
	task := newTestTask(t, ph, cn, "alice", "Water the ferns", false, "list", "garden/beds")
	if _, err := cn.DeleteListOp(ph, alice, "garden/beds", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	if got := openByID(cn, "alice")[task.ID]; got == nil || got.List != listsContentGeneralLookalike || got.Owner != garden {
		t.Errorf("the task of the list deleted: %+v", got)
	}
	if got := cn.TaskFiles.ReadLists(garden).Lists; len(got) != 1 {
		t.Errorf("garden's lists: %+v", got)
	}
	if _, err := cn.DeleteListOp(ph, alice, "garden/"+listsContentGeneralLookalike, "", false, "", ""); !listsContentRefusedWith(err, refusal.RefusedInvalid) {
		t.Errorf("General deleted with its task and no list named: %v", err)
	}
	// An undo's or an import's task whose list is gone.
	snap := jsonobj.Obj{"list": json.RawMessage(`"gone"`), "space": json.RawMessage(`"garden"`)}
	restored := &access.Task{ID: "r1", Title: "Prune"}
	if general, err := cn.placeSnapshot(alice, restored, snap, cn.TaskLists(alice)); err != nil || !general || restored.List != listsContentGeneralLookalike || restored.Owner != garden {
		t.Errorf("restored: list %q owner %q general %v", restored.List, restored.Owner, general)
	}
	cn.TaskFiles.Lock()
	path, err := cn.EnsureGeneralLocked(garden)
	cn.TaskFiles.Unlock()
	if err != nil || path != "" {
		t.Errorf("a general made beside General: %q %v", path, err)
	}
}

// A list whose name looks like general is read as general where its
// owners are concerned: a member may not make one in a space, and one
// whose entry names him (an older Zonewiki's) he manages no more than he
// would general, before and after the fallback filed a task in it; a
// rename away writes its stored owners as none.
func TestALookalikeGeneralIsItsSpacesOwners(t *testing.T) {
	t.Parallel()
	cn := listsContentOpsWiki(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	garden := taskmodel.SpaceOwner("garden")
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, bob, listsContentGeneralLookalike, false, false, "garden", ""); !listsContentGeneralNameRefusal(err, listsContentGeneralLookalike, garden) {
		t.Errorf("bob made a lookalike general in garden: %v", err)
	}
	if _, err := cn.CreateListOp(ph, alice, "beds", false, false, "garden", ""); err != nil {
		t.Fatal(err)
	}
	cn.TaskFiles.Lock()
	reg := cn.TaskFiles.ReadLists(garden)
	l := &taskfiles.List{Name: listsContentGeneralLookalike, Settings: map[string]string{}}
	l.SetOwners([]string{"bob"})
	reg.Lists = append(reg.Lists, l)
	_, err := storetest.PendingListsLanded(cn.TaskFiles, garden, reg)
	cn.TaskFiles.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	ref := "garden/" + listsContentGeneralLookalike
	unmanaged := func(when string) {
		t.Helper()
		l := cn.TaskLists(bob)[ref]
		if len(l.Owners) != 0 || cn.CanManageList(bob, l) {
			t.Errorf("%s: bob's lookalike general read with owners %v, his to manage %v", when, l.Owners, cn.CanManageList(bob, l))
		}
		if !cn.CanManageList(alice, cn.TaskLists(alice)[ref]) {
			t.Errorf("%s: alice, the space's owner, doesn't manage its lookalike general", when)
		}
	}
	unmanaged("made")
	newTestTask(t, ph, cn, "alice", "Water the ferns", false, "list", "garden/beds")
	if _, err := cn.DeleteListOp(ph, alice, "garden/beds", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	unmanaged("with alice's task")
	if _, err := cn.RenameListOp(ph, bob, ref, "todo", ""); !listsContentRefusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("bob renamed it: %v", err)
	}
	if _, err := cn.RenameListOp(ph, alice, ref, "chores", ""); err != nil {
		t.Fatal(err)
	}
	if got := cn.TaskFiles.ReadLists(garden).Find("chores"); got == nil || len(got.Owners()) != 0 {
		t.Errorf("chores' entry: %+v", got)
	}
}

// A member may not rename his list in a space to general, or to a name
// that looks like it; the space's owner may, and away again, and the list
// is no one's own then: bob, who made it, manages it under neither name.
// A list already called so isn't his to rename at all.
func TestAListRenamedToGeneralAndAwayStaysItsSpacesOwners(t *testing.T) {
	t.Parallel()
	cn := listsContentOpsWiki(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	garden := taskmodel.SpaceOwner("garden")
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, bob, "tools", false, false, "garden", ""); err != nil {
		t.Fatal(err)
	}
	if l := cn.TaskLists(bob)["garden/tools"]; !cn.CanManageList(bob, l) {
		t.Fatalf("bob's own list isn't his to manage: %+v", l)
	}
	for _, name := range []string{tasksyntax.GeneralListName, listsContentGeneralLookalike} {
		if _, err := cn.RenameListOp(ph, bob, "garden/tools", name, ""); !listsContentGeneralNameRefusal(err, name, garden) {
			t.Errorf("bob renamed his list %s: %v", name, err)
		}
		if err := cn.CheckListRename(bob, "garden/tools", name); !listsContentGeneralNameRefusal(err, name, garden) {
			t.Errorf("Rename…'s check of bob's list to %s: %v", name, err)
		}
	}
	for _, c := range []struct{ from, to string }{{"tools", tasksyntax.GeneralListName}, {tasksyntax.GeneralListName, "chores"}} {
		if _, err := cn.RenameListOp(ph, alice, "garden/"+c.from, c.to, ""); err != nil {
			t.Fatal(err)
		}
		l, ok := cn.TaskLists(bob)["garden/"+c.to]
		if !ok || len(l.Owners) != 0 || cn.CanManageList(bob, l) {
			t.Errorf("%s: there %v, owners %v, bob's to manage %v", c.to, ok, l.Owners, cn.CanManageList(bob, l))
		}
	}
	listsContentMakeGeneral(t, cn, garden)
	for _, name := range []string{listsContentGeneralLookalike, "todo"} {
		if _, err := cn.RenameListOp(ph, bob, "garden/general", name, ""); !listsContentRefusedWith(err, refusal.RefusedReadOnly) {
			t.Errorf("bob renamed garden's general to %s: %v", name, err)
		}
	}
}

// A shared task in no list at start goes to the main space's list whose
// name looks like general, when it has one.
func TestAStrayTaskGoesToTheMainSpacesLookalikeGeneral(t *testing.T) {
	t.Parallel()
	cn := listsContentOpsWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, access.AsUser("dana"), listsContentGeneralLookalike, false, false, "", ""); err != nil {
		t.Fatal(err)
	}
	listsContentWriteTasks(t, cn, taskmodel.SharedOwner(), &access.Task{ID: "x1", Title: "Stray", Owner: taskmodel.SharedOwner()})
	if err := cn.FileInGeneral(); err != nil {
		t.Fatal(err)
	}
	if got := openByID(cn, "alice")["x1"]; got == nil || got.List != listsContentGeneralLookalike {
		t.Errorf("the stray task: %+v", got)
	}
	if got := cn.TaskFiles.ReadLists(taskmodel.SharedOwner()).Lists; len(got) != 1 {
		t.Errorf("the main space's lists: %+v", got)
	}
}
