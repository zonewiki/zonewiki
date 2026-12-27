package tasks

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"
)

// pastContentRefusedSays: err is a refusal that says want.
func pastContentRefusedSays(t *testing.T, what string, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("%s: %v, want a refusal saying %q", what, err, want)
	}
}

// PositionMine places alice's tasks in her My tasks' order: at the top,
// at the bottom, right after or before another of hers, several in the
// order given, in a commit of her own registry. What it refuses (a task
// not in her My tasks, bob's included, one put by itself, a position it
// doesn't know, a connection not given her private tasks) changes no
// order and writes no commit.
func TestPositionMinePlacesWhatIsInMyTasksOnly(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	a := newTestTask(t, ph, cn, "alice", "A", true).ID
	b := newTestTask(t, ph, cn, "alice", "B", true).ID
	c := newTestTask(t, ph, cn, "alice", "C", true).ID
	bobs := newTestTask(t, ph, cn, "bob", "Bob's", true).ID
	order := func() []string { return cn.MineOrder(alice) }
	if got := order(); len(got) != 3 || !slices.Contains(got, a) || !slices.Contains(got, b) || !slices.Contains(got, c) {
		t.Fatalf("alice's My tasks: %q", got)
	}
	for _, step := range []struct {
		ids  []string
		pos  tasklogic.OrderPos
		want []string
	}{
		{[]string{a}, tasklogic.OrderPos{At: "top"}, nil},
		{[]string{c, b}, tasklogic.OrderPos{At: "after", Task: a}, []string{a, c, b}},
		{[]string{a}, tasklogic.OrderPos{At: "bottom"}, []string{c, b, a}},
		{[]string{a}, tasklogic.OrderPos{At: "before", Task: b}, []string{c, a, b}},
		{[]string{b, b}, tasklogic.OrderPos{At: "top"}, []string{b, c, a}},
	} {
		if err := cn.PositionMine(alice, step.ids, step.pos, "Reorder My tasks"); err != nil {
			t.Fatalf("%q %+v: %v", step.ids, step.pos, err)
		}
		if got := order(); step.want != nil && !slices.Equal(got, step.want) {
			t.Errorf("%q %+v: %q, want %q", step.ids, step.pos, got, step.want)
		} else if step.want == nil && got[0] != a {
			t.Errorf("%q at the top: %q", step.ids, got)
		}
	}
	if subject := storeSubjectsOf(t, cn, "~/alice/home")[0]; subject != "alice Reorder My tasks" {
		t.Errorf("the commit: %q", subject)
	}
	before, commits := order(), len(storeSubjectsOf(t, cn, "~/alice/home"))
	for what, c := range map[string]struct {
		user access.Asker
		ids  []string
		pos  tasklogic.OrderPos
		says string
	}{
		"a task of no one":     {alice, []string{"nope"}, tasklogic.OrderPos{At: "top"}, string(msgListMineNotInOrder)},
		"bob's task":           {alice, []string{bobs}, tasklogic.OrderPos{At: "top"}, string(msgListMineNotInOrder)},
		"after bob's task":     {alice, []string{a}, tasklogic.OrderPos{At: "after", Task: bobs}, string(msgListMineNotInOrder)},
		"after itself":         {alice, []string{a}, tasklogic.OrderPos{At: "after", Task: a}, string(tasklogic.MsgPositionItself)},
		"a position not known": {alice, []string{a}, tasklogic.OrderPos{At: "sideways"}, string(tasklogic.MsgPositionUnknown)},
		"a connection without her private tasks": {access.Asker{Name: "alice", NoPrivate: true},
			[]string{a}, tasklogic.OrderPos{At: "bottom"}, string(msgListMineNoPrivate)},
		"a read-only connection": {access.Asker{Name: "alice", ReadOnly: true}, []string{a}, tasklogic.OrderPos{At: "bottom"}, ""},
	} {
		err := cn.PositionMine(c.user, c.ids, c.pos, "Reorder My tasks")
		pastContentRefusedSays(t, what, err, c.says)
		if got := order(); !slices.Equal(got, before) {
			t.Errorf("%s: the order is %q, was %q", what, got, before)
		}
	}
	if len(storeSubjectsOf(t, cn, "~/alice/home")) != commits {
		t.Error("a refused reorder was committed")
	}
}

// ReorderMine hands the moves its order as My tasks shows it, and a
// refusal of theirs comes back as it is, nothing written; bob's moves
// are of his own order, alice's untouched.
func TestReorderMineWritesNothingTheMovesRefuse(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	ph := sharedtest.HoldPages(t, cn)
	a := newTestTask(t, ph, cn, "alice", "A", true).ID
	b := newTestTask(t, ph, cn, "alice", "B", true).ID
	x := newTestTask(t, ph, cn, "bob", "X", true).ID
	y := newTestTask(t, ph, cn, "bob", "Y", true).ID
	head, aliceOrder := headSHA(t, cn, "~/alice/home"), cn.MineOrder(alice)
	stop := errors.New("no such move")
	var given []string
	err := cn.ReorderMine(alice, "Reorder My tasks", func(order []string) ([]tasksyntax.TaskMove, error) {
		given = order
		return nil, stop
	})
	if !errors.Is(err, stop) || !slices.Equal(given, aliceOrder) || headSHA(t, cn, "~/alice/home") != head {
		t.Errorf("refused by its moves: %v, given %q (shown %q)", err, given, aliceOrder)
	}
	if err := cn.ReorderMine(bob, "Reorder My tasks", func(order []string) ([]tasksyntax.TaskMove, error) {
		if slices.Contains(order, a) || slices.Contains(order, b) {
			t.Errorf("bob is given alice's tasks: %q", order)
		}
		return []tasksyntax.TaskMove{{ID: x, After: y}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := cn.MineOrder(bob); !slices.Equal(got, []string{y, x}) {
		t.Errorf("bob's order: %q", got)
	}
	if got := cn.MineOrder(alice); !slices.Equal(got, aliceOrder) {
		t.Errorf("alice's order after bob's: %q, was %q", got, aliceOrder)
	}
	if err := cn.ReorderMine(access.Asker{}, "Reorder My tasks", func([]string) ([]tasksyntax.TaskMove, error) {
		t.Error("an asker of no name is given an order")
		return nil, nil
	}); err == nil {
		t.Error("an asker of no name reordered My tasks")
	}
}

// CheckListDelete says what DeleteListOp would: nothing for alice's empty
// list, a refusal for a list deleted into itself, for one a viewer can't
// manage, and for a shared list's tasks sent to a private one, the
// question for tasks going to another space; and it writes nothing.
func TestCheckListDeleteSaysWhatTheDeleteWould(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "board", false)
	mustList(t, ph, cn, "alice", "full", false)
	newTestTask(t, ph, cn, "alice", "In full", false, "list", "full")
	ownList(t, ph, cn, "alice")
	if _, err := cn.CreateListOp(ph, alice, "devboard", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	newTestTask(t, ph, cn, "alice", "In dev", false, "list", "dev/devboard")
	head, lists := headSHA(t, cn, "main", "dev", "~/alice/home"), len(cn.TaskLists(alice))
	if err := cn.CheckListDelete(alice, "board", "", false); err != nil {
		t.Errorf("alice's empty list: %v", err)
	}
	if err := cn.CheckListDelete(alice, "full", "board", true); err != nil {
		t.Errorf("a list's tasks into another of the main space: %v", err)
	}
	pastContentRefusedSays(t, "into itself", cn.CheckListDelete(alice, "board", "board", false), string(msgListDeleteSameTarget))
	if err := cn.CheckListDelete(access.AsUser("vera"), "board", "", false); err == nil {
		t.Error("a viewer may delete alice's list")
	}
	if err := cn.CheckListDelete(alice, "full", "private/own", false); !errors.Is(err, tasksyntax.ErrSharedStays) {
		t.Errorf("a shared list's tasks into a private one: %v", err)
	}
	var ask *shared.AskError
	if err := cn.CheckListDelete(alice, "dev/devboard", "board", false); !errors.As(err, &ask) {
		t.Errorf("dev's tasks into the main space aren't asked first: %v", err)
	}
	if headSHA(t, cn, "main", "dev", "~/alice/home") != head || len(cn.TaskLists(alice)) != lists {
		t.Error("a check wrote")
	}
}

// storeSubjectsOf: the first lines of the store key's versions (its
// history's, main's as any other), newest first, as "author
// subject": a user's registry is committed in their own store.
func storeSubjectsOf(t *testing.T, cn *Tasks, key storage.StoreKey) []string {
	t.Helper()
	h, err := cn.HistoryIn(key)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	err = h.Log(context.Background(), storage.LogAsk{In: storage.Whole()}, func(c storage.Change) bool {
		subject, _, _ := strings.Cut(c.Message, "\n")
		out = append(out, c.Author+" "+subject)
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
