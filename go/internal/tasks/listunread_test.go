package tasks

import (
	"errors"
	"os"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
)

// ListUnread says that a space's lists can't be read only to who sees them:
// a connection that only reads too, not one the private lists aren't given
// to, no one outside, and once the space is ended its members neither.
func TestListUnreadIsSaidOnlyToWhoSeesTheLists(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "journal", true)
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "devwork", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	for _, o := range []taskmodel.Owner{taskmodel.SpaceOwner("dev"), taskmodel.UserOwner("alice")} {
		if err := os.WriteFile(cn.TaskFiles.ListsPath(o), []byte("{nonsense"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	alice := access.AsUser("alice")
	expect := func(who access.Asker, ref string, said bool) {
		t.Helper()
		if err := cn.ListUnread(who, ref); errors.Is(err, taskfiles.ErrCorrupt) != said || !said && err != nil {
			t.Errorf("%+v, %s: %v", who, ref, err)
		}
	}
	expect(alice, "dev/devwork", true)
	expect(alice, "private/journal", true)
	expect(access.Asker{Name: "alice", ReadOnly: true}, "dev/devwork", true)
	expect(access.Asker{Name: "alice", NoPrivate: true}, "private/journal", false)
	expect(alice, "nosuch", false)
	for _, who := range []string{"bob", store.Visitor} {
		expect(access.AsUser(who), "dev/devwork", false)
		expect(access.AsUser(who), "private/alice/journal", false)
	}
	accesstest.WriteSpace(t, cn.Access, "dev", "members = alice:owns\nended = yes\n")
	expect(alice, "dev/devwork", false)
}

// An undo that puts a task back into a list whose space's lists can't be
// read says so, not that the list is gone; one that is gone is said gone,
// and so is one of a space whose lists the user doesn't see.
func TestAnUndoIntoAListThatCantBeReadIsntToldItsGone(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	devwork, err := cn.CreateListOp(ph, access.AsUser("alice"), "devwork", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	left := newTestTask(t, ph, cn, "alice", "Water the beds", false, "list", devwork)
	undo := func(list string) error {
		to := left.Clone()
		to.Title, to.List = "Before", list
		cn.TaskFiles.Lock()
		defer cn.TaskFiles.Unlock()
		_, err := cn.TaskUndoLocked(access.AsUser("alice"), []*tasklogic.TaskUndo{{ID: left.ID, To: to, Left: left}})
		return err
	}
	if err := undo("devwork"); err != nil {
		t.Fatalf("with its lists there: %v", err)
	}
	if err := undo("nosuch"); !foldersRefused(err, refusal.RefusedConflict) {
		t.Errorf("into a list that is gone: %v, want refused as gone", err)
	}
	if err := os.WriteFile(cn.TaskFiles.ListsPath(left.Owner), []byte("{nonsense"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := undo("devwork"); !errors.Is(err, taskfiles.ErrCorrupt) {
		t.Errorf("with its lists unreadable: %v, want ErrCorrupt", err)
	}
	bob := access.AsUser("bob")
	if err := cn.MayUndoTask(bob, &tasklogic.TaskUndo{ID: left.ID, To: left, Left: left}, left, cn.TaskLists(bob)); !foldersRefused(err, refusal.RefusedConflict) {
		t.Errorf("bob, who doesn't see its lists: %v, want refused as gone", err)
	}
}

// While a file that may hold a pin or a line can't be read, a change of the
// pins with none that counts is refused and writes nothing; a list is made all
// the same, without its pin, but for a private one where the user's own
// registry, which would hold it, is the file.
func TestPinsWhileListsAreUnread(t *testing.T) {
	t.Parallel()
	alice, own := access.AsUser("alice"), taskmodel.UserOwner("alice")
	const none, broken = `{"lists": []}`, "{nonsense"
	for name, c := range map[string]struct {
		breaks func(*testing.T, *Tasks)
		own    string // alice's registry meanwhile
	}{
		"a space's lists": {func(t *testing.T, cn *Tasks) {
			accesstest.ByHandAt(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev")), broken)
		}, none},
		"a space's own file": {func(t *testing.T, cn *Tasks) { accesstest.WriteSpace(t, cn.Access, "dev", "nonsense = 1\n") }, none},
		"her registry":       {func(*testing.T, *Tasks) {}, broken},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cn := membersWiki(t)
			ph := sharedtest.HoldPages(t, cn)
			mustList(t, ph, cn, "alice", "shop", false)
			path := cn.TaskFiles.ListsPath(own)
			accesstest.ByHandAt(t, cn.Access, path, c.own)
			c.breaks(t, cn)
			for what, err := range map[string]error{
				"a pin":    cn.PinListOp(alice, "shop", "1", "shop"),
				"an order": cn.PinOrderOp(alice, []string{"shop"}, "shop"),
			} {
				if !errors.Is(err, taskfiles.ErrCorrupt) {
					t.Errorf("%s: %v, want ErrCorrupt", what, err)
				}
			}
			ref, err := cn.CreateListOp(ph, alice, "fern", false, true, "", "", []string{"shop"})
			if _, made := cn.TaskLists(alice)["fern"]; err != nil || ref != "fern" || !made {
				t.Errorf("a shared list: %q, %v, made %v", ref, err, made)
			}
			if got := accesstest.File(t, cn.Access, path); got != c.own {
				t.Errorf("her registry was written:\n%s", got)
			}
			if _, err := cn.CreateListOp(ph, alice, "gifts", true, true, "", "", []string{"shop"}); errors.Is(err, taskfiles.ErrCorrupt) != (c.own == broken) {
				t.Errorf("a private list: %v", err)
			}
		})
	}
}

// Whether a pin counts is the user's own: a connection not given the space of
// their one pinned list has its new list pinned after it; pins of no list, or
// of a space they aren't in, count for none, and the new list has no pin.
func TestAPinOutOfAConnectionsSightCounts(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	ph, alice := sharedtest.HoldPages(t, cn), access.AsUser("alice")
	for user, at := range map[string]string{"alice": "dev", "bob": "design"} {
		if _, err := cn.CreateListOp(ph, access.AsUser(user), "work", false, false, at, ""); err != nil {
			t.Fatal(err)
		}
	}
	path := cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))
	for name, c := range map[string]struct{ pinned, want string }{
		"seen":   {`["dev/work"]`, `["dev/work", "seen"]`},
		"unseen": {`["dev/nosuch", "design/work", ""]`, `["dev/nosuch", "design/work", ""]`},
	} {
		accesstest.ByHandAt(t, cn.Access, path, `{"lists": [], "pinned": `+c.pinned+`}`)
		if _, err := cn.CreateListOp(ph, alice.WithSpaces([]string{"main"}), name, false, true, "", ""); err != nil {
			t.Fatal(err)
		}
		if got := accesstest.File(t, cn.Access, path); !strings.Contains(got, `"pinned": `+c.want) {
			t.Errorf("%s, with the pins %s:\n%s", name, c.pinned, got)
		}
	}
}
