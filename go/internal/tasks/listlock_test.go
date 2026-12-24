package tasks

import (
	"encoding/json"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// listLockByHand: a list whose name has a lock, from before the name was
// refused, in owner's registry.
func listLockByHand(t *testing.T, cn *Tasks, owner access.Owner, name string, owners ...string) {
	t.Helper()
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	reg := cn.TaskFiles.ReadLists(owner)
	l := tasksyntax.NewListEntry(name)
	l.SetOwners(owners)
	reg.Lists = append(reg.Lists, l)
	if _, err := storetest.PendingListsLanded(cn.TaskFiles, owner, reg); err != nil {
		t.Fatal(err)
	}
}

// listLocks: the lists of owner's registry whose name has a lock.
func listLocks(cn *Tasks, owner access.Owner) (locked []*taskfiles.List) {
	for _, l := range cn.TaskFiles.ReadLists(owner).Lists {
		if mdtext.HasLockSign(l.Name) {
			locked = append(locked, l)
		}
	}
	return locked
}

// A lock stands for what is private: no list, private or shared, is made
// or renamed with one, nor is a private list that has one from before made
// shared; the dialogs' checks say the same.
func TestNoListIsMadeRenamedOrSharedWithALock(t *testing.T) {
	t.Parallel()
	cn := listsContentOpsWiki(t)
	storetest.GitOn(t, cn.Store)
	ph, alice := sharedtest.HoldPages(t, cn), access.AsUser("alice")
	const name = "\U0001F512 shop"
	_, want := tasksyntax.CheckListName(name)
	refused := func(what string, err error) {
		t.Helper()
		if want == nil || err == nil || err.Error() != want.Error() {
			t.Errorf("%s: %v, want %v", what, err, want)
		}
	}
	for _, private := range []bool{false, true} {
		_, err := cn.CreateListOp(ph, alice, name, private, false, "", "")
		refused("made", err)
		refused("New list…'s check", cn.CheckNewList(alice, name, private, ""))
	}
	mustList(t, ph, cn, "alice", "todo", true)
	_, err := cn.RenameListOp(ph, alice, "private/todo", name, "")
	refused("renamed", err)
	refused("Rename…'s check", cn.CheckListRename(alice, "private/todo", name))

	own := taskmodel.UserOwner("alice")
	listLockByHand(t, cn, own, "\U0001F512-old")
	want = refusal.Refuse(msgListLockMove, "\U0001F512-old") // no name to choose there: renamed first
	for _, group := range []string{"", "garden"} {
		refused("shared", listsContentOrdinaryGeneralYes(t, func(yes string) error {
			_, err := cn.ShareListOp(ph, alice, "private/\U0001F512-old", group, yes, "")
			return err
		}))
		refused("Make shared…'s check", cn.CheckShareList(alice, "private/\U0001F512-old", group))
	}
	if n := len(listLocks(cn, own)); n != 1 || len(listLocks(cn, taskmodel.SharedOwner())) != 0 {
		t.Errorf("a refused list is there: %d private", n)
	}
	if ref, err := cn.RenameListOp(ph, alice, "private/\U0001F512-old", "old", ""); err != nil || ref.Ref != "private/old" {
		t.Errorf("the lock renamed away: %+v, %v", ref, err)
	}
}

// A shared list that has a lock in its name from before stays usable: it
// takes tasks, is pinned, and its settings change.
func TestAListWithALockFromBeforeStaysUsable(t *testing.T) {
	t.Parallel()
	cn := listsContentOpsWiki(t)
	storetest.GitOn(t, cn.Store)
	ph, alice := sharedtest.HoldPages(t, cn), access.AsUser("alice")
	const ref = "\U0001F512-shop"
	listLockByHand(t, cn, taskmodel.SharedOwner(), ref, "alice")
	got, err := cn.ImportTasksOp(ph, alice, json.RawMessage(`[{"title": "Bread"}]`), ref, "", "", "")
	if err != nil || len(got.IDs) != 1 {
		t.Fatalf("a task added: %+v, %v", got, err)
	}
	if b := openByID(cn, "alice")[got.IDs[0]]; b == nil || b.List != ref {
		t.Errorf("the task: %+v", b)
	}
	if err := cn.PinListOp(alice, ref, "1"); err != nil {
		t.Errorf("pinned: %v", err)
	}
	if err := cn.SetListSettingsOp(alice, ref, map[string]string{"keep": "1"}); err != nil {
		t.Errorf("its settings: %v", err)
	}
	if locked := listLocks(cn, taskmodel.SharedOwner()); len(locked) != 1 || locked[0].Settings["keep"] != "1" {
		t.Errorf("the list: %+v", locked)
	}
}

// Who sees… (MCP's move too) brings no list with a lock in its name to
// another space, where new people would read it: it stays where it is, and
// goes there once renamed.
func TestAListWithALockGoesToNoOtherSpace(t *testing.T) {
	t.Parallel()
	cn := listsContentOpsWiki(t)
	storetest.GitOn(t, cn.Store)
	ph, alice := sharedtest.HoldPages(t, cn), access.AsUser("alice")
	garden := taskmodel.SpaceOwner("garden")
	listLockByHand(t, cn, taskmodel.SharedOwner(), "\U0001F512-shop", "alice")
	listLockByHand(t, cn, garden, "\U0001F512-beds", "alice")
	move := func(ref, group string) error {
		return listsContentOrdinaryGeneralYes(t, func(yes string) error {
			_, err := cn.SetListPlaceOp(ph, alice, ref, group, yes, "")
			return err
		})
	}
	for _, c := range []struct{ ref, name, to string }{{"\U0001F512-shop", "\U0001F512-shop", "garden"}, {"garden/\U0001F512-beds", "\U0001F512-beds", ""}} {
		want := msgListLockMove.With(c.name).String()
		if err := cn.CheckListPlace(alice, c.ref, c.to); err == nil || err.Error() != want {
			t.Errorf("%s, Who sees…'s check: %v", c.ref, err)
		}
		if err := move(c.ref, c.to); err == nil || err.Error() != want {
			t.Errorf("%s moved: %v", c.ref, err)
		}
	}
	if main, beds := listLocks(cn, taskmodel.SharedOwner()), listLocks(cn, garden); len(main) != 1 || len(beds) != 1 || main[0].Name != "\U0001F512-shop" {
		t.Errorf("the lists: %+v, %+v", main, beds)
	}
	if _, err := cn.RenameListOp(ph, alice, "\U0001F512-shop", "shop", ""); err != nil {
		t.Fatal(err)
	}
	if err := move("shop", "garden"); err != nil {
		t.Errorf("renamed, then moved: %v", err)
	}
}

// An import makes no list its file names: a task of one that isn't there,
// a lock in its name or not, goes to the place's general.
func TestAnImportMakesNoListWithALock(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	got, err := cn.ImportTasksOp(ph, access.AsUser("alice"), json.RawMessage("[{\"title\": \"Bread\", \"list\": \"\U0001F512-shop\"}]"), "", "", "", "")
	if err != nil || len(got.IDs) != 1 {
		t.Fatalf("import: %+v, %v", got, err)
	}
	if b := openByID(cn, "alice")[got.IDs[0]]; b == nil || b.List != tasksyntax.GeneralListName || len(listLocks(cn, taskmodel.SharedOwner())) != 0 {
		t.Errorf("the task: %+v", b)
	}
}
