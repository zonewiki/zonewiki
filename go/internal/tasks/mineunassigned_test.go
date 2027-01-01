package tasks

import (
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/tasklogic"
)

// mineTitles: the open tasks of who's My tasks, by title.
func mineTitles(cn *Tasks, who access.Asker) []string {
	in, titles := cn.MineFilter(who, cn.TaskLists(who)), []string{}
	for _, task := range cn.TaskFiles.Open(who) {
		if in(task) {
			titles = append(titles, task.Title)
		}
	}
	slices.Sort(titles)
	return titles
}

// All tasks goes from a user's sidebar and comes back, theirs alone, each a
// commit of their own; the same again is none, and it chooses no lists.
func TestAllTasksCanBeHidden(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph, alice, bob := sharedtest.HoldPages(t, cn), access.AsUser("alice"), access.AsUser("bob")
	mustList(t, ph, cn, "alice", "diary", true)
	for _, step := range []struct {
		pin, says string
		hidden    bool
	}{
		{"0", commitwords.AllTasksHidden.Words(), true},
		{"1", commitwords.AllTasksShown.Words(), false},
	} {
		for range 2 {
			if err := cn.PinAllTasksOp(alice, step.pin); err != nil || cn.AllTasksHidden(alice) != step.hidden || cn.AllTasksHidden(bob) {
				t.Fatalf("pin %s: %v, hidden %v, bob's %v", step.pin, err, cn.AllTasksHidden(alice), cn.AllTasksHidden(bob))
			}
		}
		if got := storeSubjectsOf(t, cn, "~/alice/home"); got[0] != "alice "+step.says || got[1] == got[0] {
			t.Errorf("pin %s: the commits %q", step.pin, got[:2])
		}
	}
	if err := cn.PinAllTasksOp(alice, "first"); !listsContentRefusedWith(err, refusal.RefusedInvalid) {
		t.Errorf("pin first: %v", err)
	}
	if err := cn.PinAllTasksOp(access.AsUser("nobody"), "0"); err == nil {
		t.Error("who has no registry hides it")
	}
}

// A shared list's unassigned tasks are in the My tasks of who chose that,
// nobody else's, until they choose otherwise, each a commit of their own;
// what someone has never is. A private list has no such choice, a word that
// is none and a list they don't see are refused.
func TestUnassignedTasksOfAChosenListAreInMyTasks(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph, alice, bob := sharedtest.HoldPages(t, cn), access.AsUser("alice"), access.AsUser("bob")
	mustList(t, ph, cn, "alice", "shop", false)
	mustList(t, ph, cn, "alice", "work", false)
	mustList(t, ph, cn, "alice", "diary", true)
	newTestTask(t, ph, cn, "alice", "Free", false, "list", "shop")
	newTestTask(t, ph, cn, "alice", "Bob's", false, "list", "shop", "assignee", "bob")
	newTestTask(t, ph, cn, "alice", "Free work", false, "list", "work")
	for _, step := range []struct {
		show, says string
		mine       []string
	}{
		{"1", commitwords.ListUnassignedShown.Words("shop"), []string{"Free"}},
		{"0", commitwords.ListUnassignedHidden.Words("shop"), []string{}},
	} {
		if err := cn.SetMineUnassignedOp(alice, "shop", step.show); err != nil {
			t.Fatal(err)
		}
		if got := mineTitles(cn, alice); !slices.Equal(got, step.mine) {
			t.Errorf("show %s: alice's My tasks %q, want %q", step.show, got, step.mine)
		}
		if got := mineTitles(cn, bob); !slices.Equal(got, []string{"Bob's"}) {
			t.Errorf("show %s: bob's My tasks %q", step.show, got)
		}
		if got := storeSubjectsOf(t, cn, "~/alice/home")[0]; got != "alice "+step.says {
			t.Errorf("show %s: the commit %q, want %q", step.show, got, step.says)
		}
	}
	// A private list has none, one marked while it was shared too.
	if cn.OffersMineUnassigned(cn.TaskLists(alice)["private/diary"]) || !cn.OffersMineUnassigned(cn.TaskLists(alice)["shop"]) {
		t.Error("offered for a private list, or not for a shared one")
	}
	for _, c := range []struct{ who, list, show, says string }{
		{"alice", "private/diary", "1", msgListUnassignedPrivate.With("diary").String()},
		{"alice", "shop", "maybe", string(msgListUnassignedInvalid)},
		{"bob", "private/diary", "1", shared.MsgNoList.With("private/diary").String()},
	} {
		if err := cn.SetMineUnassignedOp(access.AsUser(c.who), c.list, c.show); err == nil || err.Error() != c.says {
			t.Errorf("%s, %s, show %s: %v, want %q", c.who, c.list, c.show, err, c.says)
		}
	}
	if err := cn.SetMineUnassignedOp(alice, "shop", "maybe"); !listsContentRefusedWith(err, refusal.RefusedInvalid) {
		t.Errorf("show maybe: %v", err)
	}
}

// In My order the unassigned tasks stand under all that is the user's, also
// before anything is ranked; one put at the bottom by an assistant goes under
// them. The browser is given what has a place alone.
func TestUnassignedTasksAreUnderTheUsersOwnInMyOrder(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph, alice := sharedtest.HoldPages(t, cn), access.AsUser("alice")
	mustList(t, ph, cn, "alice", "shop", false)
	id := map[string]string{}
	for _, c := range [][2]string{{"one", "alice"}, {"two", "alice"}, {"free", ""}} {
		id[c[0]] = newTestTask(t, ph, cn, "alice", c[0], false, "list", "shop", "assignee", c[1]).ID
	}
	if err := cn.SetMineUnassignedOp(alice, "shop", "1"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		move, at     string
		shown, given []string // given: nil while nothing is ranked
	}{
		{"", "", []string{"two", "one", "free"}, nil},
		{"one", "top", []string{"one", "two", "free"}, []string{"one", "two"}},
		{"one", "bottom", []string{"two", "free", "one"}, []string{"two", "free", "one"}},
	} {
		if c.move != "" {
			if err := cn.PositionMine(alice, []string{id[c.move]}, tasklogic.OrderPos{At: c.at}, "Reorder My tasks"); err != nil {
				t.Fatal(err)
			}
		}
		ids := func(titles []string) (out []string) {
			for _, title := range titles {
				out = append(out, id[title])
			}
			return out
		}
		if got := cn.MineOrder(alice); !slices.Equal(got, ids(c.shown)) {
			t.Errorf("%s %s: My order %q, want %q", c.move, c.at, got, ids(c.shown))
		}
		if got := cn.MinePlaces(alice); !slices.Equal(got, ids(c.given)) || (got == nil) != (c.given == nil) {
			t.Errorf("%s %s: the browser is given %q, want %q", c.move, c.at, got, ids(c.given))
		}
	}
}

// The choice shows only what its user sees: a list of a space they were
// taken off, or that is archived or closed, gives no task and is marked
// nowhere, and does again once the space is back as it was; a connection
// not given the space, or its user's private place, gets no more than
// without the choice.
func TestAChosenListTheUserNoLongerSeesGivesNoTask(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	const members = "members = alice:writes, carol:owns\n"
	accesstest.WriteSpace(t, cn.Access, "dev", members)
	ph, alice := sharedtest.HoldPages(t, cn), access.AsUser("alice")
	if _, err := cn.CreateListOp(ph, alice, "todo", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	newTestTask(t, ph, cn, "alice", "Free", false, "list", "dev/todo")
	if err := cn.SetMineUnassignedOp(alice, "dev/todo", "1"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		what, space string
		who         access.Asker
		shows       bool
	}{
		{"a member", members, alice, true},
		{"one who reads the space", "members = alice:reads, carol:owns\n", alice, true},
		{"taken off", "members = carol:owns\n", alice, false},
		{"archived", members + "archived = yes\n", alice, false},
		{"closed", members + "ended = yes\n", alice, false},
		{"a connection without the private place", members, access.Asker{Name: "alice", NoPrivate: true}, false},
		{"a member again", members, alice, true},
	} {
		accesstest.WriteSpace(t, cn.Access, "dev", c.space)
		if got := slices.Contains(mineTitles(cn, c.who), "Free"); got != c.shows {
			t.Errorf("%s: in My tasks %v, want %v", c.what, got, c.shows)
		}
		if got := cn.TaskLists(c.who)["dev/todo"].MineUnassigned; got != c.shows {
			t.Errorf("%s: the list marked %v, want %v", c.what, got, c.shows)
		}
	}
}
