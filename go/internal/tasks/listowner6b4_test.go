package tasks

import (
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/taskmodel"
)

// ListOwner: the owner a task put in a list would have, as a write's
// "list" names it (applyList reads it so): the Inbox ("" too) the user's
// own, a list they see its owner's, a space's general not made yet that
// space's for a new task only; none for a list they don't see, one of no
// name, and the Inbox of one who has none or lacks it (inboxRefused).
func TestListOwner6b4(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	accesstest.Groups(t, cn.Access, nil, "alice:dev", "bob")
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
		old  bool // an existing task's (not fresh)
	}{
		{alice, "", taskmodel.UserOwner("alice"), true, false},
		{alice, "inbox", taskmodel.UserOwner("alice"), true, false},
		{alice, board, taskmodel.SharedOwner(), true, false},
		{alice, mine, taskmodel.UserOwner("alice"), true, false},
		{alice, "dev/general", taskmodel.SpaceOwner("dev"), true, false},
		{bob, "dev/general", taskmodel.Owner{}, false, false},
		{alice, secret, taskmodel.Owner{}, false, false},
		{alice, "nolist", taskmodel.Owner{}, false, false},
		{access.Asker{}, "", taskmodel.Owner{}, false, false},
		{access.Asker{Name: "alice", NoPrivate: true}, "", taskmodel.Owner{}, false, false}, // without her private place, as Save refuses
		{alice, board, taskmodel.SharedOwner(), true, true},
		{alice, "dev/general", taskmodel.Owner{}, false, true},
	} {
		got, ok := cn.ListOwner(c.who, c.ref, !c.old)
		if ok != c.ok || ok && got != c.want {
			t.Errorf("ListOwner(%q, %q) = %q, %v; want %q, %v", c.who.Name, c.ref, got, ok, c.want, c.ok)
		}
	}
}
