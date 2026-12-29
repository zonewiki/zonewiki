package tasks

// A task's files under a change of the settings a request runs across
// (acrossChange).

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/place"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// heldWiki: alice owns the space recipes and bob writes there, dana is an
// admin; the settings file's path, to change it.
func heldWiki(t *testing.T) (*Tasks, string) {
	t.Helper()
	cn, path := configContent(t, storetest.EntriesUser("alice", "")+storetest.EntriesUser("bob", "")+storetest.EntriesUser("dana", "role = admin\n"))
	accesstest.WriteSpace(t, cn.Access, "recipes", "members = alice:owns, bob:writes\n")
	return cn, path
}

// acrossChange: change is made and in effect as this returns, whatever
// runs; across gives an asker of a request let in before it (Asker.Since).
func acrossChange(t *testing.T, cn *Tasks, change func()) (across func(access.Asker) access.Asker) {
	t.Helper()
	before := cn.Settings()
	change()
	if cn.Settings() == before {
		t.Fatal("the change isn't in effect")
	}
	return func(user access.Asker) access.Asker {
		user.Since = before
		return user
	}
}

// A task's files follow its place at once: bob, taken off recipes, uploads
// to a task of its list no more and sees its files no more.
func TestATaskFileUploadIsRefusedAtOnceToAMemberRemoved(t *testing.T) {
	t.Parallel()
	cn, _ := heldWiki(t)
	bob := access.AsUser("bob")
	ph := sharedtest.HoldPages(t, cn)
	list, err := cn.CreateListOp(ph, access.AsUser("alice"), "soups", false, false, "recipes", "")
	if err != nil {
		t.Fatal(err)
	}
	files := place.PlaceOfTask(newTestTask(t, ph, cn, "alice", "Soup", false, "list", list).ID, taskmodel.SpaceOwner("recipes"))
	if cn.MayUpload(bob, files) != nil {
		t.Fatal("bob doesn't upload to the task's files before the change")
	}
	across := acrossChange(t, cn, func() { accesstest.WriteSpace(t, cn.Access, "recipes", "members = alice:owns\n") })
	for _, bob := range []access.Asker{bob, across(bob)} {
		if cn.MayUpload(bob, files) == nil {
			t.Error("bob, taken off recipes, uploads to a task of its list")
		}
		if cn.Sees(files, bob) {
			t.Error("bob, taken off recipes, sees the files of a task of its list")
		}
	}
}
