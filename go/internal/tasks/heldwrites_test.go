package tasks

// A task's files under a change of the settings held back by a request
// running (whileHeld).

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared/sharedtest"
)

// heldWiki: alice owns the space recipes and bob writes there, dana is an
// admin; the settings file's path, to change it.
func heldWiki(t *testing.T) (*Tasks, string) {
	t.Helper()
	cn, path := configContent(t, entriesUser("alice", "")+entriesUser("bob", "")+entriesUser("dana", "role = admin\n"))
	writeSpace(t, cn, "recipes", "members = alice:owns, bob:writes\n")
	return cn, path
}

// whileHeld: change is made while a request is held open (BeginRequest),
// so it waits for that request; check is asked then, before it ends. As it
// returns the change is in effect; it gives the settings from before, those
// a request running across the change was let in under (Asker.Since).
func whileHeld(t *testing.T, cn *Tasks, change, check func()) (before *people.Settings) {
	t.Helper()
	before = cn.Settings()
	cn.BeginRequest()
	defer cn.EndRequest()
	change()
	if cn.Settings() != before || cn.LatestSettings() == before {
		t.Fatal("the change isn't waiting for the request held open")
	}
	check()
	return before
}

// A task's files follow its place under a change waiting: bob, taken off
// recipes, uploads to a task of its list no more, while he still sees the
// files until the swap.
func TestATaskFileUploadIsRefusedAtOnceToAMemberRemoved(t *testing.T) {
	t.Parallel()
	cn, _ := heldWiki(t)
	bob := access.AsUser("bob")
	ph := sharedtest.HoldPages(t, cn)
	list, err := cn.CreateListOp(ph, access.AsUser("alice"), "soups", false, false, "recipes", "")
	if err != nil {
		t.Fatal(err)
	}
	files := place.PlaceOfTask(newTestTask(t, ph, cn, "alice", "Soup", false, "list", list).ID)
	if cn.MayUpload(bob, files) != nil {
		t.Fatal("bob doesn't upload to the task's files before the change")
	}
	bob.Since = whileHeld(t, cn, func() { writeSpace(t, cn, "recipes", "members = alice:owns\n") }, func() {
		if cn.MayUpload(bob, files) == nil {
			t.Error("bob, taken off recipes, uploads to a task of its list")
		}
		if !cn.Sees(files, bob) {
			t.Error("what bob reads changed before the swap")
		}
	})
	if cn.MayUpload(bob, files) == nil {
		t.Error("bob, taken off recipes, uploads in a request let in before the swap")
	}
}
