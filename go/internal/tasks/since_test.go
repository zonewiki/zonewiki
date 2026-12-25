package tasks

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/tasklogic"
)

// A count made by a request running across a change, of the tasks it read
// before it, isn't given to the user's next request: bob, taken off
// recipes, isn't told how many tasks it has.
func TestACountMadeAcrossAChangeIsNotKept(t *testing.T) {
	t.Parallel()
	cn, _ := heldWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	list, err := cn.CreateListOp(ph, access.AsUser("alice"), "soups", false, false, "recipes", "")
	if err != nil {
		t.Fatal(err)
	}
	newTestTask(t, ph, cn, "alice", "Soup", false, "list", list)
	request := func() *shared.Req {
		bob := access.AsUser("bob")
		bob.Since = cn.Settings()
		return &shared.Req{User: bob}
	}
	counted := 0
	count := func(rq *shared.Req) int {
		return cn.KeptCountsFor(rq, "mine", func() tasklogic.TaskCounts {
			counted++
			return tasklogic.TaskCounts{Count: len(cn.OpenTasksFor(rq))}
		}).Count
	}
	if count(request()) != 1 || count(request()) != 1 || counted != 1 {
		t.Fatalf("bob's count was made %d times before the change, want once, of one task", counted)
	}
	across := request()
	cn.OpenTasksFor(across)
	accesstest.WriteSpace(t, cn.Access, "recipes", "members = alice:owns\n")
	if cn.Settings() == across.User.Since {
		t.Fatal("the change isn't in effect")
	}
	count(across)
	if n := count(request()); n != 0 {
		t.Errorf("bob's next request counts %d open tasks, of a space he was taken off", n)
	}
}
