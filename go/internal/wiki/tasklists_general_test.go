package wiki

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/content"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// makeGeneral: the list general of the place owner, as Zonewiki makes it
// for a task that loses its list (no one makes one by hand).
func makeGeneral(t *testing.T, wk *Wiki, owner access.Owner) {
	t.Helper()
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	if owner.Personal() { // one made before the name was kept
		reg := wk.TaskFiles.ReadLists(owner)
		reg.Lists = append(reg.Lists, &taskfiles.List{Name: tasksyntax.GeneralListName, Settings: map[string]string{}})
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
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	wk, _ := configWiki(t, user("alice", "groups = shared\n")+user("bob", ""))
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, "index.md"), []byte("# Home\n\nWelcome.\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	space := taskmodel.SpaceOwner("shared")
	if _, err := wk.CreateListOp(access.AsUser("alice"), "plans", false, false, "shared", ""); err == nil {
		t.Error("a list made in the space shared")
	}
	for _, o := range []access.Owner{taskmodel.UserOwner("alice"), taskmodel.SharedOwner, space} {
		makeGeneral(t, wk, o)
	}
	lists := wk.TaskLists(access.AsUser("alice"))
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
	for _, task := range []*access.Task{{ID: "x", List: "ghost", Owner: taskmodel.SharedOwner}, {ID: "y", List: "ghost", Owner: taskmodel.SpaceOwner("dev")}} {
		lists := wk.TaskLists(access.AsUser("alice"))
		if ref := tasksyntax.TaskListRef(task, lists); ref != "" {
			t.Errorf("a task of the list ghost of %q is in %q", task.Owner, ref)
		}
		if tasksyntax.InScope(task, "general", lists, "") || tasksyntax.InScope(task, "dev/general", lists, "") {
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
	if err := wk.RepinSpaceGenerals(); err != nil {
		t.Fatal(err)
	}
	if got := wk.TaskFiles.ReadLists(taskmodel.UserOwner("alice")).Pinned; !slices.Equal(got, []string{"private/mine", "dev/general"}) {
		t.Errorf("alice's pins: %v", got)
	}
	if got := wk.TaskFiles.ReadLists(taskmodel.UserOwner("bob")).Pinned; !slices.Equal(got, []string{"general"}) {
		t.Errorf("bob's pins: %v", got)
	}
	makeGeneral(t, wk, taskmodel.SharedOwner)
	if got := refsOf(wk.PinnedLists(access.AsUser("alice"), wk.TaskLists(access.AsUser("alice")))); !slices.Equal(got, []string{"private/mine", "dev/general"}) {
		t.Errorf("alice's pinned lists with the main space's general: %v", got)
	}
	// Once only: a pin of the main space's general made since stays.
	pin("alice", "general")
	wk.SetUpTasks()
	if got := wk.TaskFiles.ReadLists(taskmodel.UserOwner("alice")).Pinned; !slices.Equal(got, []string{"general"}) {
		t.Errorf("alice's pin of the main space's general: %v", got)
	}
}

// generalLookalike: a list name that looks like general (listNameKey),
// a full-width one: names are kept in lower case, so General is general.
const generalLookalike = "ｇｅｎｅｒａｌ"

// ordinaryGeneralYes: op, given the yes to the question it asks first
// (a move to another space) when it asks one.
func ordinaryGeneralYes(t *testing.T, op func(yes string) error) error {
	t.Helper()
	err := op("")
	if ask := (*AskError)(nil); errors.As(err, &ask) {
		return op(ask.Digest())
	}
	return err
}

// generalNameRefusal: err is generalNameRefused's refusal of the name
// given to a list of owner's place.
func generalNameRefusal(err error, name string, owner access.Owner) bool {
	return refusedWith(err, refusal.RefusedInvalid) && err.Error() == content.MsgListGeneralNotOwner.With(name, tasksyntax.PlaceWords(owner)).String()
}

// generalMoveRefusal: err is generalNameRefused's refusal of a list
// called name brought into owner's place (Who sees…, Make shared…).
func generalMoveRefusal(err error, name string, owner access.Owner) bool {
	return refusedWith(err, refusal.RefusedInvalid) && err.Error() == content.MsgListGeneralMoveNotOwner.With(name, tasksyntax.PlaceWords(owner)).String()
}

// Without users there are no owners: whoever writes makes a list called
// general, renames one to it and away.
func TestWithoutUsersAnyoneNamesAListGeneral(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, nil)
	if _, err := wk.CreateListOp(access.Asker{}, tasksyntax.GeneralListName, false, false, "", ""); err != nil {
		t.Fatalf("general made: %v", err)
	}
	if _, err := wk.CreateListOp(access.Asker{}, "shop", false, false, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.RenameListOp(access.Asker{}, "general", "chores", ""); err != nil {
		t.Fatalf("general renamed away: %v", err)
	}
	if _, err := wk.RenameListOp(access.Asker{}, "shop", generalLookalike, ""); err != nil {
		t.Fatalf("shop renamed to a lookalike general: %v", err)
	}
}

// Only a space's owners make a list called general there, or rename one
// to it and away; a member's is refused, the dialog's check says so too.
// A general made or renamed so is its space's owners' to manage
// (tasksyntax.ListInfoOf), not the maker's.
func TestOnlyItsSpacesOwnersMakeAGeneral(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	garden := taskmodel.SpaceOwner("garden")
	if _, err := wk.CreateListOp(bob, tasksyntax.GeneralListName, false, false, "garden", ""); !generalNameRefusal(err, tasksyntax.GeneralListName, garden) {
		t.Errorf("bob, who writes in garden, made its general: %v", err)
	}
	if err := wk.CheckNewList(bob, tasksyntax.GeneralListName, false, "garden"); !generalNameRefusal(err, tasksyntax.GeneralListName, garden) {
		t.Errorf("New list…'s check of bob's general in garden: %v", err)
	}
	if _, _, _, ok := wk.NewListAt(bob, "general", "spaces/garden/beds.md"); ok {
		t.Error("Create the list offered bob garden's general")
	}
	if _, err := wk.CreateListOp(alice, tasksyntax.GeneralListName, false, false, "garden", ""); err != nil {
		t.Fatalf("alice's general in garden: %v", err)
	}
	if _, err := wk.RenameListOp(bob, "garden/general", "mine", ""); !refusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("bob renamed garden's general, its owners' to manage: %v", err)
	}
	if _, err := wk.CreateListOp(alice, generalLookalike, false, false, "garden", ""); !refusedWith(err, refusal.RefusedExists) {
		t.Errorf("a second general in garden: %v", err)
	}
	if _, err := wk.RenameListOp(alice, "garden/general", "chores", ""); err != nil {
		t.Fatalf("garden's general renamed by its owner: %v", err)
	}
	if _, err := wk.RenameListOp(alice, "garden/chores", generalLookalike, ""); err != nil {
		t.Fatalf("renamed to General: %v", err)
	}
	mustList(t, wk, "alice", "mine", true)
	if _, err := wk.RenameListOp(alice, "private/mine", tasksyntax.GeneralListName, ""); err != nil {
		t.Errorf("her private list renamed general: %v", err)
	}
	if got := wk.TaskFiles.ReadLists(taskmodel.SpaceOwner("garden")).Lists; len(got) != 1 || got[0].Name != generalLookalike {
		t.Errorf("garden's lists: %+v", got)
	}
}

// The main space's general is its owners' to make (dana, the admin, by
// admins:owns), not alice's, who writes there; a user's own list may be
// called general by them. Where who owns the space can't be read (its
// file broken), the name is refused to its owner too.
func TestAGeneralIsMadeByItsPlacesOwnersAlone(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	alice := access.AsUser("alice")
	if _, err := wk.CreateListOp(alice, tasksyntax.GeneralListName, false, false, "", ""); !generalNameRefusal(err, tasksyntax.GeneralListName, taskmodel.SharedOwner) {
		t.Errorf("alice made the main space's general: %v", err)
	}
	if _, err := wk.CreateListOp(access.AsUser("dana"), tasksyntax.GeneralListName, false, false, "", ""); err != nil {
		t.Errorf("dana's general in the main space: %v", err)
	}
	if _, err := wk.CreateListOp(access.AsUser("bob"), tasksyntax.GeneralListName, true, false, "", ""); err != nil {
		t.Errorf("bob's own list called general: %v", err)
	}
	garden := taskmodel.SpaceOwner("garden")
	if err := wk.GeneralNameRefused(alice, tasksyntax.GeneralListName, garden, false); err != nil {
		t.Fatalf("alice, garden's owner: %v", err)
	}
	if err := os.WriteFile(wk.StatePath(people.SpaceFilesDir, "garden"), []byte("not a setting\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	if err := wk.GeneralNameRefused(alice, tasksyntax.GeneralListName, garden, false); !generalNameRefusal(err, tasksyntax.GeneralListName, garden) {
		t.Errorf("garden's file broken, alice gives a list its name: %v", err)
	}
}

// Renaming a general away writes its owners as none, so that owners an
// older Zonewiki left in its entry (read as none while it is general)
// don't come to manage it under its new name.
func TestRenamingAGeneralAwayDropsTheOwnersItsEntryKept(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	garden := taskmodel.SpaceOwner("garden")
	wk.TaskFiles.Lock()
	reg := wk.TaskFiles.ReadLists(garden)
	l := &taskfiles.List{Name: tasksyntax.GeneralListName, Settings: map[string]string{}}
	l.SetOwners([]string{"bob"})
	reg.Lists = append(reg.Lists, l)
	_, err := wk.TaskFiles.WriteListsOf(garden, reg)
	wk.TaskFiles.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if got := wk.TaskLists(access.AsUser("bob"))["garden/general"].Owners; len(got) != 0 {
		t.Fatalf("garden's general read with owners %v", got)
	}
	if _, err := wk.RenameListOp(access.AsUser("alice"), "garden/general", "chores", ""); err != nil {
		t.Fatal(err)
	}
	if got := wk.TaskFiles.ReadLists(garden).Find("chores"); got == nil || len(got.Owners()) != 0 {
		t.Errorf("chores' entry: %+v", got)
	}
	if _, err := wk.RenameListOp(access.AsUser("bob"), "garden/chores", "jobs", ""); !refusedWith(err, refusal.RefusedReadOnly) {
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
	wk := opsWiki(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	writeSpace(t, wk, "orchard", "title = The orchard\nmembers = alice:owns, bob:writes\n")
	makeGeneral(t, wk, taskmodel.SpaceOwner("garden"))
	move := func(to string) error {
		return ordinaryGeneralYes(t, func(yes string) error {
			_, err := wk.SetListPlaceOp(alice, "garden/general", to, yes, "")
			return err
		})
	}
	if err := wk.CheckListPlace(alice, "garden/general", ""); !generalMoveRefusal(err, tasksyntax.GeneralListName, taskmodel.SharedOwner) {
		t.Errorf("the dialog's check of garden's general to the main space: %v", err)
	}
	if err := move(""); !generalMoveRefusal(err, tasksyntax.GeneralListName, taskmodel.SharedOwner) {
		t.Errorf("garden's general to the main space, not alice's: %v", err)
	}
	makeGeneral(t, wk, taskmodel.SharedOwner)
	if err := move(""); err == nil || err.Error() != content.MsgListPlaceTaken.With(tasksyntax.GeneralListName, tasksyntax.PlaceWords(taskmodel.SharedOwner)).String() {
		t.Errorf("garden's general to the main space, which has one: %v", err)
	}
	if err := move("orchard"); err != nil {
		t.Fatalf("garden's general to orchard, alice's: %v", err)
	}
	mustList(t, wk, "bob", "mine", true)
	if _, err := wk.RenameListOp(bob, "private/mine", tasksyntax.GeneralListName, ""); err != nil {
		t.Fatalf("bob's own list renamed general: %v", err)
	}
	garden := taskmodel.SpaceOwner("garden")
	if err := wk.CheckShareList(bob, "private/general", "garden"); !generalMoveRefusal(err, tasksyntax.GeneralListName, garden) {
		t.Errorf("the dialog's check of bob's general shared with garden: %v", err)
	}
	if err := ordinaryGeneralYes(t, func(yes string) error {
		_, err := wk.ShareListOp(bob, "private/general", "garden", yes, "")
		return err
	}); !generalMoveRefusal(err, tasksyntax.GeneralListName, garden) {
		t.Errorf("bob's general shared with garden: %v", err)
	}
	mustList(t, wk, "alice", "mine", true)
	if _, err := wk.RenameListOp(alice, "private/mine", generalLookalike, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.ShareListOp(alice, "private/"+generalLookalike, "", "", ""); !refusedWith(err, refusal.RefusedExists) {
		t.Errorf("her General made shared beside the main space's general: %v", err)
	}
	if err := ordinaryGeneralYes(t, func(yes string) error {
		_, err := wk.ShareListOp(alice, "private/"+generalLookalike, "garden", yes, "")
		return err
	}); err != nil {
		t.Errorf("her General made shared with garden, which has none now: %v", err)
	}
	if wk.TaskFiles.ReadLists(taskmodel.SpaceOwner("orchard")).Find(tasksyntax.GeneralListName) == nil || wk.TaskFiles.ReadLists(garden).Find(generalLookalike) == nil {
		t.Error("the lists aren't where they went")
	}
	if wk.TaskFiles.ReadLists(taskmodel.UserOwner("bob")).Find(tasksyntax.GeneralListName) == nil {
		t.Error("bob's general isn't his own still")
	}
}

// Where a shared task that loses its list goes, a list of its place whose
// name looks like general takes it: none is made beside it. Deleting that
// list with tasks and no list named is refused, as general's is.
func TestATaskThatLosesItsListGoesToALookalikeGeneral(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	alice := access.AsUser("alice")
	garden := taskmodel.SpaceOwner("garden")
	for _, l := range []string{generalLookalike, "beds"} {
		if _, err := wk.CreateListOp(alice, l, false, false, "garden", ""); err != nil {
			t.Fatal(err)
		}
	}
	task := newTestTask(t, wk, "alice", "Water the ferns", false, "list", "garden/beds")
	if _, err := wk.DeleteListOp(alice, "garden/beds", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	if got := openByID(wk, "alice")[task.ID]; got == nil || got.List != generalLookalike || got.Owner != garden {
		t.Errorf("the task of the list deleted: %+v", got)
	}
	if got := wk.TaskFiles.ReadLists(garden).Lists; len(got) != 1 {
		t.Errorf("garden's lists: %+v", got)
	}
	if _, err := wk.DeleteListOp(alice, "garden/"+generalLookalike, "", false, "", ""); !refusedWith(err, refusal.RefusedInvalid) {
		t.Errorf("General deleted with its task and no list named: %v", err)
	}
	// An undo's or an import's task whose list is gone.
	snap := JSONObj{"list": json.RawMessage(`"gone"`), "space": json.RawMessage(`"garden"`)}
	restored := &access.Task{ID: "r1", Title: "Prune"}
	if general := wk.PlaceSnapshot(alice, restored, snap, wk.TaskLists(alice)); !general || restored.List != generalLookalike || restored.Owner != garden {
		t.Errorf("restored: list %q owner %q general %v", restored.List, restored.Owner, general)
	}
	wk.TaskFiles.Lock()
	path, err := wk.EnsureGeneralLocked(garden)
	wk.TaskFiles.Unlock()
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
	wk := opsWiki(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	garden := taskmodel.SpaceOwner("garden")
	if _, err := wk.CreateListOp(bob, generalLookalike, false, false, "garden", ""); !generalNameRefusal(err, generalLookalike, garden) {
		t.Errorf("bob made a lookalike general in garden: %v", err)
	}
	if _, err := wk.CreateListOp(alice, "beds", false, false, "garden", ""); err != nil {
		t.Fatal(err)
	}
	wk.TaskFiles.Lock()
	reg := wk.TaskFiles.ReadLists(garden)
	l := &taskfiles.List{Name: generalLookalike, Settings: map[string]string{}}
	l.SetOwners([]string{"bob"})
	reg.Lists = append(reg.Lists, l)
	_, err := wk.TaskFiles.WriteListsOf(garden, reg)
	wk.TaskFiles.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	ref := "garden/" + generalLookalike
	unmanaged := func(when string) {
		t.Helper()
		l := wk.TaskLists(bob)[ref]
		if len(l.Owners) != 0 || wk.CanManageList(bob, l) {
			t.Errorf("%s: bob's lookalike general read with owners %v, his to manage %v", when, l.Owners, wk.CanManageList(bob, l))
		}
	}
	unmanaged("made")
	newTestTask(t, wk, "alice", "Water the ferns", false, "list", "garden/beds")
	if _, err := wk.DeleteListOp(alice, "garden/beds", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	unmanaged("with alice's task")
	if _, err := wk.RenameListOp(bob, ref, "mine", ""); !refusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("bob renamed it: %v", err)
	}
	if _, err := wk.RenameListOp(alice, ref, "chores", ""); err != nil {
		t.Fatal(err)
	}
	if got := wk.TaskFiles.ReadLists(garden).Find("chores"); got == nil || len(got.Owners()) != 0 {
		t.Errorf("chores' entry: %+v", got)
	}
}

// A member may not rename his list in a space to general, or to a name
// that looks like it; the space's owner may, and away again, and the list
// is no one's own then: bob, who made it, manages it under neither name.
// A list already called so isn't his to rename at all.
func TestAListRenamedToGeneralAndAwayStaysItsSpacesOwners(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	garden := taskmodel.SpaceOwner("garden")
	if _, err := wk.CreateListOp(bob, "tools", false, false, "garden", ""); err != nil {
		t.Fatal(err)
	}
	if l := wk.TaskLists(bob)["garden/tools"]; !wk.CanManageList(bob, l) {
		t.Fatalf("bob's own list isn't his to manage: %+v", l)
	}
	for _, name := range []string{tasksyntax.GeneralListName, generalLookalike} {
		if _, err := wk.RenameListOp(bob, "garden/tools", name, ""); !generalNameRefusal(err, name, garden) {
			t.Errorf("bob renamed his list %s: %v", name, err)
		}
		if err := wk.CheckListRename(bob, "garden/tools", name); !generalNameRefusal(err, name, garden) {
			t.Errorf("Rename…'s check of bob's list to %s: %v", name, err)
		}
	}
	for _, c := range []struct{ from, to string }{{"tools", tasksyntax.GeneralListName}, {tasksyntax.GeneralListName, "chores"}} {
		if _, err := wk.RenameListOp(alice, "garden/"+c.from, c.to, ""); err != nil {
			t.Fatal(err)
		}
		l, ok := wk.TaskLists(bob)["garden/"+c.to]
		if !ok || len(l.Owners) != 0 || wk.CanManageList(bob, l) {
			t.Errorf("%s: there %v, owners %v, bob's to manage %v", c.to, ok, l.Owners, wk.CanManageList(bob, l))
		}
	}
	makeGeneral(t, wk, garden)
	for _, name := range []string{generalLookalike, "mine"} {
		if _, err := wk.RenameListOp(bob, "garden/general", name, ""); !refusedWith(err, refusal.RefusedReadOnly) {
			t.Errorf("bob renamed garden's general to %s: %v", name, err)
		}
	}
}

// A shared task in no list at start goes to the main space's list whose
// name looks like general, when it has one.
func TestAStrayTaskGoesToTheMainSpacesLookalikeGeneral(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	if _, err := wk.CreateListOp(access.AsUser("dana"), generalLookalike, false, false, "", ""); err != nil {
		t.Fatal(err)
	}
	writeTasks(t, wk, taskmodel.SharedOwner, &access.Task{ID: "x1", Title: "Stray", Owner: taskmodel.SharedOwner})
	if err := wk.FileInGeneral(); err != nil {
		t.Fatal(err)
	}
	if got := openByID(wk, "alice")["x1"]; got == nil || got.List != generalLookalike {
		t.Errorf("the stray task: %+v", got)
	}
	if got := wk.TaskFiles.ReadLists(taskmodel.SharedOwner).Lists; len(got) != 1 {
		t.Errorf("the main space's lists: %+v", got)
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
	if err := os.Remove(wk.SpaceGeneralPinsPath()); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	wk.SetUpTasks()
	if got := wk.TaskFiles.ReadLists(own).Pinned; !slices.Equal(got, []string{"general"}) {
		t.Errorf("alice's pins: %v", got)
	}
	if !pagefiles.Exists(wk.SpaceGeneralPinsPath()) {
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
	if err := wk.RepinSpaceGenerals(); err != nil {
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
	for _, f := range wk.TaskFiles.Files([]access.Owner{taskmodel.SharedOwner}) {
		tasks, err := taskfiles.ReadStrict(f.Path)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range tasks {
			x.List = ""
		}
		if err := taskfiles.Write(f.Path, tasks, false); err != nil {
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
	_ = os.Remove(wk.SpaceGeneralPinsPath())
	wk.SetUpTasks()
	if got := wk.TaskFiles.ReadLists(own).Pinned; !slices.Equal(got, []string{"dev/general"}) {
		t.Errorf("alice's pin of dev's general after the upgrade start: %v", got)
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
	if err := wk.RepinSpaceGenerals(); err == nil {
		t.Fatal("no error for bob's registry")
	}
	if got := wk.TaskFiles.ReadLists(taskmodel.UserOwner("alice")).Pinned; !slices.Equal(got, []string{"general"}) {
		t.Errorf("alice's pins: %v", got)
	}
	if pagefiles.Exists(wk.SpaceGeneralPinsPath()) {
		t.Error("the mark is written")
	}
}

// repinGeneralSetUp: dev and the main space with a general each, alice's
// pin of general (the main space's), and no mark: what a start then reads.
func repinGeneralSetUp(t *testing.T) (*Wiki, access.Owner) {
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
	if err := os.Remove(wk.SpaceGeneralPinsPath()); err != nil && !os.IsNotExist(err) {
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
			if pagefiles.Exists(wk.SpaceGeneralPinsPath()) {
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
			if !pagefiles.Exists(wk.SpaceGeneralPinsPath()) {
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
	if err := wk.RepinSpaceGenerals(); err == nil {
		t.Error("no error for dev's registry")
	}
	if got := wk.TaskFiles.ReadLists(own).Pinned; !slices.Equal(got, []string{"general"}) {
		t.Errorf("alice's pins: %v", got)
	}
	if pagefiles.Exists(wk.SpaceGeneralPinsPath()) {
		t.Error("the mark is written")
	}
	if err := os.WriteFile(path, good, 0o666); err != nil {
		t.Fatal(err)
	}
	if err := wk.RepinSpaceGenerals(); err != nil {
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
	for _, f := range wk.TaskFiles.Files([]access.Owner{taskmodel.SharedOwner}) {
		tasks, err := taskfiles.ReadStrict(f.Path)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range tasks {
			x.List = ""
		}
		if err := taskfiles.Write(f.Path, tasks, false); err != nil {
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
	_ = os.Remove(wk.SpaceGeneralPinsPath())
	wk.SetUpTasks()
	if wk.TaskFiles.ReadLists(taskmodel.SharedOwner).Find(tasksyntax.GeneralListName) != nil {
		t.Error("the main general is made")
	}
	if err := os.WriteFile(path, good, 0o666); err != nil {
		t.Fatal(err)
	}
	wk.SetUpTasks()
	if got := wk.TaskFiles.ReadLists(own).Pinned; !slices.Equal(got, []string{"dev/general"}) {
		t.Errorf("alice's pins once mended: %v", got)
	}
	if wk.TaskFiles.ReadLists(taskmodel.SharedOwner).Find(tasksyntax.GeneralListName) == nil {
		t.Error("no main general once mended")
	}
}

// repinPinGeneralOfAlice: dev with a general, alice's pin of general and
// no main general: a start renames it to dev's when it can read all.
func repinPinGeneralOfAlice(t *testing.T) (*Wiki, access.Owner) {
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
func repinFailsThenMends(t *testing.T, wk *Wiki, own access.Owner, mend func()) {
	t.Helper()
	if err := wk.RepinSpaceGenerals(); err == nil {
		t.Error("no error")
	}
	mend() // first: alice's registry is in spaces/ too
	if got := wk.TaskFiles.ReadLists(own).Pinned; !slices.Equal(got, []string{"general"}) {
		t.Errorf("alice's pins: %v", got)
	}
	if pagefiles.Exists(wk.SpaceGeneralPinsPath()) {
		t.Error("the mark is written")
	}
	if err := wk.RepinSpaceGenerals(); err != nil {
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
	path := wk.StatePath(people.SpaceFilesDir, "dev")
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
	dir := filepath.Join(wk.Cfg.Data, place.SpacesDir)
	unreadable(t, dir)
	repinFailsThenMends(t, wk, own, func() {
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	})
}
