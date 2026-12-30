package tasks

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// keptOrderOpen, keptOrderShut: the settings of the space dev, open and closed.
const (
	keptOrderOpen = "members = alice:owns\n"
	keptOrderShut = keptOrderOpen + "ended = yes\n"
)

var keptOrderAlice = access.AsUser("alice")

// keptOrderNarrow: alice's connection that was given the main space and her
// private place, not dev.
var keptOrderNarrow = access.Asker{Name: "alice", OnlySpaces: true, Spaces: []string{"main"}}

// keptOrderLists: alice's lists a and b of the main space and dev/devwork of
// the space dev, pinned in the order a, dev/devwork, b.
func keptOrderLists(t *testing.T, ph shared.PagesHeld, cn *Tasks) {
	t.Helper()
	for _, l := range [][2]string{{"a", ""}, {"devwork", "dev"}, {"b", ""}} {
		if _, err := cn.CreateListOp(ph, keptOrderAlice, l[0], false, true, l[1], "", nil); err != nil {
			t.Fatal(err)
		}
	}
}

// keptOrderRegistry: alice's own registry as it is stored.
func keptOrderRegistry(t *testing.T, cn *Tasks) *taskfiles.Registry {
	t.Helper()
	reg, err := cn.TaskFiles.ReadListsStrict(taskmodel.UserOwner("alice"))
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// keptOrderHidden: the ways dev's lists and tasks aren't seen for a while:
// who asks meanwhile, and what brings them back.
func keptOrderHidden(damaged func(cn *Tasks) string) map[string]func(t *testing.T, cn *Tasks) (access.Asker, func()) {
	return map[string]func(t *testing.T, cn *Tasks) (access.Asker, func()){
		"a connection not given dev": func(*testing.T, *Tasks) (access.Asker, func()) { return keptOrderNarrow, func() {} },
		"dev closed": func(t *testing.T, cn *Tasks) (access.Asker, func()) {
			accesstest.WriteSpace(t, cn.Access, "dev", keptOrderShut)
			return keptOrderAlice, func() { accesstest.WriteSpace(t, cn.Access, "dev", keptOrderOpen) }
		},
		"dev's file unreadable": func(t *testing.T, cn *Tasks) (access.Asker, func()) {
			path := damaged(cn)
			good, ok := accesstest.Read(cn.Access, accesstest.Rel(cn.Access, path))
			if !ok {
				t.Fatalf("no file %s", path)
			}
			accesstest.ByHandAt(t, cn.Access, path, "{nonsense")
			return keptOrderAlice, func() { accesstest.ByHandAt(t, cn.Access, path, good) }
		},
	}
}

// keptOrderTasks: alice's My tasks, of two tasks of dev and three of her
// own, ranked p1 d1 p2 d2 p3 unless unranked; and their names by id.
func keptOrderTasks(t *testing.T, cn *Tasks, ph shared.PagesHeld, unranked bool) (id, name map[string]string) {
	t.Helper()
	id, name = map[string]string{}, map[string]string{}
	var ranked []string
	for _, n := range []string{"p1", "d1", "p2", "d2", "p3"} {
		if n[0] == 'd' {
			id[n] = newTestTask(t, ph, cn, "alice", n, false, "list", "dev/devwork", "assignee", "alice").ID
		} else {
			id[n] = newTestTask(t, ph, cn, "alice", n, true).ID
		}
		name[id[n]] = n
		ranked = append(ranked, id[n])
	}
	if !unranked {
		if err := cn.PositionMine(keptOrderAlice, ranked, tasklogic.OrderPos{At: "top"}, "Reorder My tasks"); err != nil {
			t.Fatal(err)
		}
	}
	return id, name
}

func keptOrderNames(name map[string]string, ids []string) string {
	var out []string
	for _, id := range ids {
		out = append(out, name[id])
	}
	return strings.Join(out, " ")
}

// A move in My tasks while some of its tasks aren't seen (a connection not
// given their space, the space closed, their file unreadable) leaves those
// where they were among the others; and who moves is shown none of them.
func TestReorderMineKeepsUnseenTasksOnEveryStore(t *testing.T) {
	onEachStore(t, func(t *testing.T) {
		devTasks := func(cn *Tasks) string {
			return cn.TaskFiles.PathIn(taskmodel.SpaceOwner("dev"), "devwork", "tasks.json")
		}
		for how, hide := range keptOrderHidden(devTasks) {
			for _, c := range []struct {
				at, by string // of p2; by: p1 or p3
				want   string
			}{
				{"top", "", "p2 p1 d1 d2 p3"},
				{"bottom", "", "p1 d1 d2 p3 p2"},
				{"after", "p1", "p1 p2 d1 d2 p3"},
				{"before", "p3", "p1 d1 d2 p2 p3"},
			} {
				t.Run(how+" "+c.at, func(t *testing.T) {
					cn := membersWiki(t)
					ph := sharedtest.HoldPages(t, cn)
					keptOrderLists(t, ph, cn)
					id, name := keptOrderTasks(t, cn, ph, false)
					who, back := hide(t, cn)
					if got := keptOrderNames(name, cn.MineOrder(who)); got != "p1 p2 p3" {
						t.Fatalf("shown meanwhile: %q", got)
					}
					if err := cn.PositionMine(who, []string{id["p2"]}, tasklogic.OrderPos{At: c.at, Task: id[c.by]}, "Reorder My tasks"); err != nil {
						t.Fatal(err)
					}
					if got := keptOrderNames(name, cn.MineOrder(who)); strings.Contains(got, "d") {
						t.Errorf("shown after: %q", got)
					}
					back()
					if got := keptOrderNames(name, cn.MineOrder(keptOrderAlice)); got != c.want {
						t.Errorf("seen again: %q, want %q", got, c.want)
					}
				})
			}
		}
	})
}

// The first move in My tasks, by a connection not given dev: dev's tasks,
// which nobody ranked, are new to the order, on top, newest first.
func TestFirstReorderMineLeavesUnseenTasksNew(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	keptOrderLists(t, ph, cn)
	id, name := keptOrderTasks(t, cn, ph, true)
	before := keptOrderNames(name, cn.MineOrder(keptOrderAlice))
	if before != "p3 p2 p1 d2 d1" {
		t.Fatalf("before: %q", before)
	}
	if err := cn.PositionMine(keptOrderNarrow, []string{id["p1"]}, tasklogic.OrderPos{At: "top"}, "Reorder My tasks"); err != nil {
		t.Fatal(err)
	}
	if got := keptOrderNames(name, cn.MineOrder(keptOrderAlice)); got != "d2 d1 p1 p3 p2" {
		t.Errorf("after: %q", got)
	}
}

// What a connection not given dev sends about dev's tasks is taken as about
// tasks there are none of: refused in the same words, and in a move of the
// browser's kind neither moved nor a place to move to.
func TestReorderMineTellsNothingOfUnseenTasks(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	keptOrderLists(t, ph, cn)
	id, name := keptOrderTasks(t, cn, ph, false)
	const none = "0a1b2c3d-0000-4000-8000-00000000abcd"
	for what, ask := range map[string]func(id string) error{
		"moved": func(id string) error {
			return cn.PositionMine(keptOrderNarrow, []string{id}, tasklogic.OrderPos{At: "top"}, "Reorder My tasks")
		},
		"moved by it": func(by string) error {
			return cn.PositionMine(keptOrderNarrow, []string{id["p1"]}, tasklogic.OrderPos{At: "after", Task: by}, "Reorder My tasks")
		},
	} {
		hidden, unknown := ask(id["d1"]), ask(none)
		if hidden == nil || unknown == nil || hidden.Error() != unknown.Error() {
			t.Errorf("%s: a hidden task %v, one there is none of %v", what, hidden, unknown)
		}
	}
	move := func(m tasksyntax.TaskMove) {
		t.Helper()
		if err := cn.ReorderMine(keptOrderNarrow, "Reorder My tasks", func(order []string) ([]tasksyntax.TaskMove, error) {
			if got := keptOrderNames(name, order); strings.Contains(got, "d") {
				t.Errorf("the moves are given %q", got)
			}
			return []tasksyntax.TaskMove{m}, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	move(tasksyntax.TaskMove{ID: id["d2"], Before: id["p1"]})
	if got := keptOrderNames(name, cn.MineOrder(keptOrderAlice)); got != "p1 d1 p2 d2 p3" {
		t.Errorf("a hidden task was moved: %q", got)
	}
	move(tasksyntax.TaskMove{ID: id["p3"], After: id["d1"], Before: id["p2"]})
	if got := keptOrderNames(name, cn.MineOrder(keptOrderAlice)); got != "p1 d1 p3 p2 d2" {
		t.Errorf("put by a hidden task: %q", got)
	}
}

// The saved order lets go of a task who moves sees is closed; one a
// connection doesn't see stays until one who does moves, and one nobody can
// tell of (deleted) stays and is shown to nobody.
func TestReorderMineDropsClosedTasksAlone(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	keptOrderLists(t, ph, cn)
	id, name := keptOrderTasks(t, cn, ph, false)
	for _, n := range []string{"p2", "d1"} {
		data := jsonobj.Obj{}
		data.Set("completed", true)
		if _, err := cn.UpdateTask(keptOrderAlice, id[n], data, ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := cn.DeleteTask(keptOrderAlice, id["d2"], "Delete task"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		who  access.Asker
		want string
	}{{keptOrderNarrow, "p3 p1 d1 d2"}, {keptOrderAlice, "p3 p1 d2"}} {
		if err := cn.PositionMine(c.who, []string{id["p3"]}, tasklogic.OrderPos{At: "top"}, "Reorder My tasks"); err != nil {
			t.Fatal(err)
		}
		if got := keptOrderNames(name, keptOrderRegistry(t, cn).Order); got != c.want {
			t.Errorf("saved: %q, want %q", got, c.want)
		}
	}
	if got := keptOrderNames(name, cn.MineOrder(keptOrderAlice)); got != "p3 p1" {
		t.Errorf("shown: %q", got)
	}
}

// The pinned lists put in another order while one of them isn't seen: it
// stays pinned, at its place.
func TestPinOrderKeepsUnseenPinsOnEveryStore(t *testing.T) {
	onEachStore(t, func(t *testing.T) {
		devLists := func(cn *Tasks) string { return cn.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev")) }
		for how, hide := range keptOrderHidden(devLists) {
			t.Run(how, func(t *testing.T) {
				cn := membersWiki(t)
				ph := sharedtest.HoldPages(t, cn)
				keptOrderLists(t, ph, cn)
				who, back := hide(t, cn)
				if err := cn.PinOrderOp(who, []string{"b", "dev/devwork", "a"}); err != nil {
					t.Fatal(err)
				}
				if got := listsContentRefsOf(cn.PinnedLists(who, cn.TaskLists(who))); !slices.Equal(got, []string{"b", "a"}) {
					t.Errorf("shown meanwhile: %q", got)
				}
				back()
				if got := listsContentRefsOf(cn.PinnedLists(keptOrderAlice, cn.TaskLists(keptOrderAlice))); !slices.Equal(got, []string{"b", "dev/devwork", "a"}) {
					t.Errorf("seen again: %q", got)
				}
			})
		}
	})
}

// A registry of the user's own that can't be read refuses both, and is left
// as it is.
func TestOrdersInAnUnreadableRegistryAreRefusedOnEveryStore(t *testing.T) {
	onEachStore(t, func(t *testing.T) {
		cn := membersWiki(t)
		ph := sharedtest.HoldPages(t, cn)
		keptOrderLists(t, ph, cn)
		id, name := keptOrderTasks(t, cn, ph, false)
		path := cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))
		good := keptOrderRegistry(t, cn).Encode()
		accesstest.ByHandAt(t, cn.Access, path, "{nonsense")
		for what, err := range map[string]error{
			"pins": cn.PinOrderOp(keptOrderAlice, []string{"b", "a"}),
			"My tasks": cn.ReorderMine(keptOrderAlice, "Reorder My tasks", func([]string) ([]tasksyntax.TaskMove, error) {
				return []tasksyntax.TaskMove{{ID: id["p3"]}}, nil
			}),
		} {
			if !errors.Is(err, taskfiles.ErrCorrupt) {
				t.Errorf("%s: %v, want refused as unreadable", what, err)
			}
		}
		if _, err := cn.TaskFiles.ReadListsStrict(taskmodel.UserOwner("alice")); !errors.Is(err, taskfiles.ErrCorrupt) {
			t.Errorf("written over: %v", err)
		}
		accesstest.ByHandAt(t, cn.Access, path, good)
		reg := keptOrderRegistry(t, cn)
		if got := keptOrderNames(name, reg.Order); got != "p1 d1 p2 d2 p3" || !slices.Equal(reg.Pinned, []string{"a", "dev/devwork", "b"}) {
			t.Errorf("after: %q, pins %q", got, reg.Pinned)
		}
	})
}

// A task of a private space of alice's that is closed keeps its place in a
// move, though TasksOfIDs, which looks at the open spaces alone, says no
// task has its id: what it calls gone can't be let go of the order.
func TestReorderMineKeepsTasksOfAClosedPrivateSpace(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	const space, open = "~alice/journal", "title = Journal\n"
	keptOrderLists(t, ph, cn)
	id, name := keptOrderTasks(t, cn, ph, false)
	accesstest.WriteSpace(t, cn.Access, space, open)
	listsContentJournalList(t, cn, "todo")
	const j = "j-todo" // the task it makes
	name[j] = "j"
	if err := cn.PositionMine(keptOrderAlice, []string{j}, tasklogic.OrderPos{At: "after", Task: id["p1"]}, "Reorder My tasks"); err != nil {
		t.Fatal(err)
	}
	accesstest.WriteSpace(t, cn.Access, space, open+"ended = yes\n")
	if _, gone := cn.TasksOfIDs(keptOrderAlice, map[string]bool{j: true}); !gone[j] {
		t.Error("TasksOfIDs tells a closed private space's task from a deleted one: MineOrderToSave could let go of the deleted")
	}
	if err := cn.PositionMine(keptOrderAlice, []string{id["p3"]}, tasklogic.OrderPos{At: "top"}, "Reorder My tasks"); err != nil {
		t.Fatal(err)
	}
	accesstest.WriteSpace(t, cn.Access, space, open)
	if got := keptOrderNames(name, cn.MineOrder(keptOrderAlice)); got != "p3 p1 j d1 p2 d2" {
		t.Errorf("open again: %q", got)
	}
}
