package content

import (
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/taskmodel"
)

func TestARenameAsksWhoWritesUnderTheTaskFilesLock(t *testing.T) {
	t.Parallel()
	cn := listsContentOpsWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "beds", false, false, "garden", ""); err != nil {
		t.Fatal(err)
	}
	data := jsonobj.Obj{}
	data.Set("title", "Sow #seed")
	data.Set("tags", []string{"seed"})
	data.Set("list", "garden/beds")
	if _, err := cn.CreateTask(access.AsUser("bob"), data, "Create task"); err != nil {
		t.Fatal(err)
	}
	if err := whileTasksHeld(t, cn, "members = bob:owns, alice:reads\n", func() error {
		_, err := cn.RenameListOp(ph, access.AsUser("alice"), "garden/beds", "rows", "")
		return err
	}); err == nil {
		t.Error("alice renamed garden's list after she was made to only read")
	}
	if err := whileTasksHeld(t, cn, "members = alice:owns, bob:reads\n", func() error {
		_, err := cn.RenameTagOp(ph, access.AsUser("bob"), "seed", "sprout", false, "")
		return err
	}); err == nil {
		t.Error("bob renamed a tag of garden's after he was made to only read")
	}
	if lists := cn.TaskLists(access.AsUser("alice")); lists["garden/beds"].Name != "beds" {
		t.Errorf("garden's lists: %v", lists)
	}
}

// A tag on a task of a closed space is no tag in use to its members
// (SeesTasksAt): a member's rename of their own #foo to #zebra, which only
// a closed task carries, isn't told that #zebra is in use, as someone
// outside the space isn't, and leaves the closed task as it was.
func TestATagOfAClosedTaskIsNoneInUse(t *testing.T) {
	t.Parallel()
	cn := listsContentOpsWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	ref, err := cn.CreateListOp(ph, access.AsUser("alice"), "beds", false, false, "garden", "")
	if err != nil {
		t.Fatal(err)
	}
	closed := jsonobj.Obj{}
	closed.Set("title", "Water")
	closed.Set("tags", []string{"zebra"})
	closed.Set("list", ref)
	own := jsonobj.Obj{}
	own.Set("title", "Sow")
	own.Set("tags", []string{"foo"})
	for _, data := range []jsonobj.Obj{closed, own} {
		if _, err := cn.CreateTask(access.AsUser("alice"), data, "Create task"); err != nil {
			t.Fatal(err)
		}
	}
	accesstest.WriteSpace(t, cn.Access, "garden", "title = The garden\nmembers = alice:owns, bob:writes\nended = true\n")
	file := filepath.Join(cn.TaskFiles.Dir(taskmodel.SpaceOwner("garden")), "lists", "beds", "tasks.json")
	before := accesstest.File(t, cn.Access, file)
	if _, err := cn.RenameTagOp(ph, access.AsUser("alice"), "foo", "zebra", false, ""); err != nil {
		t.Errorf("alice's rename: %v", err)
	}
	if after := accesstest.File(t, cn.Access, file); len(before) == 0 || after != before {
		t.Errorf("the closed task changed:\n%s", after)
	}
}
