package wiki

import (
	"errors"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
)

// The helpers of the tests of moves between spaces, which moved to
// go/internal/content (spacemoves_test.go), that the wiki's tests still
// call (tasklists_test.go, taskpartway_test.go).

// taskMoveWiki: alice (in dev), bob and carol, editors, and vera, a viewer;
// the spaces garden (alice owns it, bob writes), yard (alice and carol
// write) and wide (everyone writes); a list in each, board and later in
// the main space, devboard in dev, and alice's private own.
func taskMoveWiki(t *testing.T) *Wiki {
	t.Helper()
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	wk, _ := configWiki(t, user("alice", "groups = dev\n")+user("bob", "")+user("carol", "")+user("vera", "role = viewer\n"))
	writeSpace(t, wk, "garden", "members = alice:owns, bob:writes\n")
	writeSpace(t, wk, "yard", "members = alice:writes, carol:writes\n")
	writeSpace(t, wk, "wide", "members = everyone:writes\n")
	for _, l := range []struct{ name, space string }{{"board", ""}, {"later", ""}, {"devboard", "dev"}, {"beds", "garden"}, {"plots", "yard"}, {"all", "wide"}} {
		if _, err := wk.CreateListOp(access.AsUser("alice"), l.name, false, false, l.space, ""); err != nil {
			t.Fatal(err)
		}
	}
	ownList(t, wk, "alice")
	return wk
}

// moveTask: the task id moved to the list to by user, with confirm ("":
// none); the error the write answers.
func moveTask(wk *Wiki, user, id, to, confirm string) error {
	data := JSONObj{}
	data.Set("list", to)
	if confirm != "" {
		data.Set("confirm", confirm)
	}
	_, err := wk.UpdateTask(access.AsUser(user), id, data, "")
	return err
}

// question: the question err asks, "" for none.
func question(err error) string {
	var ask *AskError
	if errors.As(err, &ask) {
		return ask.Text()
	}
	return ""
}
