package tasks

import (
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/taskmodel"
)

// ListOwner: the owner a task put in a list would have, as a write's
// "list" names it: the Inbox ("" too) the user's own, a list they see
// its owner's, a space's general not made yet that space's; none for a
// list they don't see, one of no name, and the Inbox of one who has
// none.
func TestListOwner6b4(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	withGroups(t, cn, nil, "alice:dev", "bob")
	ph := sharedtest.HoldPages(t, cn)
	board := mustList(t, ph, cn, "alice", "board", false)
	mine := mustList(t, ph, cn, "alice", "own", true)
	secret := mustList(t, ph, cn, "bob", "secret", true)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	for _, c := range []struct {
		who  access.Asker
		ref  string
		want taskmodel.Owner
		ok   bool
	}{
		{alice, "", taskmodel.UserOwner("alice"), true},
		{alice, "inbox", taskmodel.UserOwner("alice"), true},
		{alice, board, taskmodel.SharedOwner(), true},
		{alice, mine, taskmodel.UserOwner("alice"), true},
		{alice, "dev/general", taskmodel.SpaceOwner("dev"), true},
		{bob, "dev/general", taskmodel.Owner{}, false},
		{alice, secret, taskmodel.Owner{}, false},
		{alice, "nolist", taskmodel.Owner{}, false},
		{access.Asker{}, "", taskmodel.Owner{}, false},
	} {
		got, ok := cn.ListOwner(c.who, c.ref)
		if ok != c.ok || ok && got != c.want {
			t.Errorf("ListOwner(%q, %q) = %q, %v; want %q, %v", c.who.Name, c.ref, got, ok, c.want, c.ok)
		}
	}
}
