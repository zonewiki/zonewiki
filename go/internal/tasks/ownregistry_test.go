package tasks

import (
	"errors"
	"maps"
	"slices"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// ownRegistryOrder: the door whose words for a connection without the
// private place are its own.
const ownRegistryOrder = "My tasks' order"

// ownRegistryWrites: every write into who's own registry, by what it
// changes.
func ownRegistryWrites(cn *Tasks, who access.Asker) map[string]error {
	set := map[string]string{"view": "open"}
	tabs := tabsStoreSet("x")
	return map[string]error{
		"a pin":                 cn.PinListOp(who, "shop", "1"),
		"the pins' order":       cn.PinOrderOp(who, []string{"shop"}),
		ownRegistryOrder:        cn.PositionMine(who, []string{"nope"}, tasklogic.OrderPos{At: "top"}, "Reorder My tasks"),
		"My tasks' settings":    cn.SetMineParams(who, "list=mine", set),
		"the Inbox's settings":  cn.SetInboxParams(who, "list=inbox", set),
		"My tasks' tabs":        cn.SetTabs(who, tasksyntax.MineTabs, nil, tabs),
		"the Inbox's tabs":      cn.SetTabs(who, tasksyntax.InboxTabs, nil, tabs),
		"own tabs of All tasks": cn.SetTabs(who, tasksyntax.OwnAllTabs, nil, tabs[1:]),
		"own tabs of a list":    cn.SetOwnListTabs(who, "shop", nil, tabs[1:]),
	}
}

// Who may write a user's own registry is one answer, whatever is written
// there: who has none (the nameless asker), a connection not given the
// private place, a viewer, a connection that only reads and one whose home
// is being deleted are each refused in the same words, the order of My
// tasks alone saying its own of the private place; no registry is written.
// Who changes nothing anywhere (a visitor, a viewer, one disabled meanwhile, a
// connection that only reads) is told that before anything of the private
// place: not that the connection wasn't given it, nor that it is going.
func TestOwnRegistryRefusedAlikeAtEveryDoor(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	mustList(t, sharedtest.HoldPages(t, cn), cn, "alice", "shop", false)
	s := cn.Settings()
	cn.Current.Store(s.WithSpaceBook(s.Spaces().WithGoing(map[place.Place]string{{Kind: place.OfUser, Name: "bob"}: "1"})))
	var paths []string
	for _, u := range []string{"alice", "bob", "carol", "vera", store.Visitor} {
		paths = append(paths, cn.TaskFiles.ListsPath(taskmodel.UserOwner(u)))
	}
	paths = append(paths, cn.TaskFiles.ListsPath(taskmodel.SharedOwner()))
	before := ownListTabsSaveFiles(t, cn, paths)
	gone := access.Asker{Name: "carol", Since: s} // in a request let in before her account was disabled
	for what, c := range map[string]struct {
		who   access.Asker
		kind  refusal.Refusal
		says  string
		order string // what ownRegistryOrder says, where it says its own
	}{
		"nameless":                  {access.Asker{}, refusal.RefusedInvalid, MsgTaskNoInbox.With().String(), ""},
		"without private":           {access.Asker{Name: "alice", NoPrivate: true}, refusal.RefusedInvalid, access.MsgNoPrivate.With().String(), string(msgListMineNoPrivate)},
		"home going":                {access.AsUser("bob"), refusal.RefusedConflict, access.MsgPrivateGoing.With().String(), string(msgListMineNoPrivate)},
		"viewer":                    {access.AsUser("vera"), refusal.RefusedReadOnly, access.MsgReadOnly.With().String(), ""},
		"read only":                 {access.Asker{Name: "alice", ReadOnly: true}, refusal.RefusedReadOnly, access.MsgReadOnlyConnection.With().String(), ""},
		"visitor":                   {access.AsUser(store.Visitor), refusal.RefusedReadOnly, access.MsgVisitor.With().String(), ""},
		"viewer without private":    {access.Asker{Name: "vera", NoPrivate: true}, refusal.RefusedReadOnly, access.MsgReadOnly.With().String(), ""},
		"read only without private": {access.Asker{Name: "alice", ReadOnly: true, NoPrivate: true}, refusal.RefusedReadOnly, access.MsgReadOnlyConnection.With().String(), ""},
		"read only, home going":     {access.Asker{Name: "bob", ReadOnly: true}, refusal.RefusedReadOnly, access.MsgReadOnlyConnection.With().String(), ""},
		"disabled meanwhile":        {gone, refusal.RefusedReadOnly, cn.WriteRefused(gone, place.Place{}).String(), ""},
	} {
		for door, err := range ownRegistryWrites(cn, c.who) {
			kind, says := c.kind, c.says
			if door == ownRegistryOrder && c.order != "" {
				kind, says = refusal.RefusedInvalid, c.order
			}
			if !listsContentRefusedWith(err, kind) || err.Error() != says {
				t.Errorf("%s, %s: %v, want %q", what, door, err, says)
			}
		}
	}
	if after := ownListTabsSaveFiles(t, cn, paths); !slices.Equal(after, before) {
		t.Errorf("written:\n%q\nbefore:\n%q", after, before)
	}
}

// Who may write their own registry is asked again under the lock that
// covers the write (changeRegistryLocked): one made a viewer, or disabled,
// after the first look is refused as such and nothing is written.
func TestOwnRegistryRightAskedAgainAtTheWrite(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	before := cn.Settings()
	alice := access.Asker{Name: "alice", Since: before}
	path := cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))
	for what, now := range map[string]people.User{
		"made a viewer": {Name: "alice", Role: people.RoleViewer},
		"disabled":      {Name: "alice", Role: people.RoleEditor, Disabled: true},
	} {
		cn.Current.Store(before)
		err := cn.ReorderMine(alice, "Reorder My tasks", func([]string) ([]tasksyntax.TaskMove, error) {
			users := maps.Clone(before.Users)
			users["alice"] = &now
			cn.Current.Store(before.WithUsers(users))
			return nil, nil
		})
		if err == nil {
			t.Errorf("%s under the lock: written", what)
		}
		if got := accesstest.File(t, cn.Access, path); got != "" {
			t.Errorf("%s under the lock: written:\n%s", what, got)
		}
	}
	cn.Current.Store(before)
	if err := cn.ReorderMine(alice, "Reorder My tasks", func([]string) ([]tasksyntax.TaskMove, error) { return nil, nil }); err != nil || accesstest.File(t, cn.Access, path) == "" {
		t.Errorf("with her right as it was: %v", err)
	}
}

// A change of a registry holds the task files' lock from its reading to its
// commit: a pin made meanwhile waits, and both are kept.
func TestOwnRegistryChangesWaitForEachOther(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	mustList(t, sharedtest.HoldPages(t, cn), cn, "alice", "shop", false)
	alice, pinned := access.AsUser("alice"), make(chan error, 1)
	if err := cn.ReorderMine(alice, "Reorder My tasks", func([]string) ([]tasksyntax.TaskMove, error) {
		go func() { pinned <- cn.PinListOp(alice, "shop", "1") }()
		select {
		case err := <-pinned:
			t.Errorf("a pin written while the order was being changed: %v", err)
			pinned <- err
		case <-time.After(200 * time.Millisecond): // held by the lock: never answers in here
		}
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := <-pinned; err != nil {
		t.Fatal(err)
	}
	reg := cn.TaskFiles.ReadLists(taskmodel.UserOwner("alice"))
	if !reg.OrderSet || !slices.Equal(reg.Pinned, []string{"shop"}) {
		t.Errorf("the order kept %v, the pins %q", reg.OrderSet, reg.Pinned)
	}
}

// A task's change that also places it in My tasks is refused whole, the
// task as it was, where the order can't be written: by a connection not
// given the private place, in the order's own words, and over a registry
// that can't be read, which stays as it is.
func TestATaskIsNotChangedWhereItsPlaceInMyTasksIsRefused(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	task := newTestTask(t, sharedtest.HoldPages(t, cn), cn, "alice", "Shared", false)
	path := cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))
	change := func(who access.Asker) error {
		_, err := cn.ChangeTask(who, task.ID, tasklogic.TaskChange{Data: changeTaskData(`{"title": "Changed", "assignee": "alice"}`), Mine: &tasklogic.OrderPos{At: "top"}})
		return err
	}
	if err := change(access.Asker{Name: "alice", NoPrivate: true}); !listsContentRefusedWith(err, refusal.RefusedInvalid) || err.Error() != string(msgListMineNoPrivate) {
		t.Errorf("without private: %v", err)
	}
	const broken = "{nonsense"
	accesstest.ByHandAt(t, cn.Access, path, broken)
	if err := change(access.AsUser("alice")); !errors.Is(err, taskfiles.ErrCorrupt) {
		t.Errorf("a registry that can't be read: %v", err)
	}
	if got := accesstest.File(t, cn.Access, path); got != broken {
		t.Errorf("written over:\n%s", got)
	}
	for _, x := range cn.TaskFiles.Open(access.AsUser("alice")) {
		if x.ID == task.ID && x.Title != "Shared" {
			t.Errorf("the task was changed: %q", x.Title)
		}
	}
}

// A pin asks for the list first, then for the registry, then for the word:
// a list that isn't there is said though the registry can't be read, a
// registry that can't be read refuses and stays as it is, and a word that
// is none writes nothing.
func TestPinRefusedWritesNothing(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	mustList(t, sharedtest.HoldPages(t, cn), cn, "alice", "shop", false)
	alice := access.AsUser("alice")
	path := cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))
	if err := cn.PinListOp(alice, "shop", "maybe"); !listsContentRefusedWith(err, refusal.RefusedInvalid) || err.Error() != string(msgListPinInvalid) {
		t.Errorf("a word that is none: %v", err)
	}
	if got := accesstest.File(t, cn.Access, path); got != "" {
		t.Errorf("written:\n%s", got)
	}
	const broken = "{nonsense"
	accesstest.ByHandAt(t, cn.Access, path, broken)
	for _, pin := range []string{"0", "1", "first", "maybe"} {
		if err := cn.PinListOp(alice, "shop", pin); !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("pin %s in a registry that can't be read: %v", pin, err)
		}
	}
	if err := cn.PinListOp(alice, "nope", "1"); err == nil || err.Error() != shared.MsgNoList.With("nope").String() {
		t.Errorf("a list that isn't there: %v", err)
	}
	if got := accesstest.File(t, cn.Access, path); got != broken {
		t.Errorf("written over:\n%s", got)
	}
}

// Each pin is a commit of the user's own that says what it did.
func TestPinSaysWhatItDidInItsCommit(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph, alice := sharedtest.HoldPages(t, cn), access.AsUser("alice")
	mustList(t, ph, cn, "alice", "shop", false)
	mustList(t, ph, cn, "alice", "work", false)
	for _, step := range []struct {
		list, pin, says string
		pins            []string
	}{
		{"shop", "1", commitwords.ListPinned.Words("shop"), []string{"shop"}},
		{"work", "first", commitwords.ListPinnedFirst.Words("work"), []string{"work", "shop"}},
		{"work", "0", commitwords.ListUnpinned.Words("work"), []string{"shop"}},
	} {
		if err := cn.PinListOp(alice, step.list, step.pin); err != nil {
			t.Fatal(err)
		}
		if got := storeSubjectsOf(t, cn, "~/alice/home")[0]; got != "alice "+step.says {
			t.Errorf("%s %s: the commit %q, want %q", step.list, step.pin, got, step.says)
		}
		if got := listsContentRefsOf(cn.PinnedLists(alice, cn.TaskLists(alice))); !slices.Equal(got, step.pins) {
			t.Errorf("%s %s: pins %q", step.list, step.pin, got)
		}
	}
}
