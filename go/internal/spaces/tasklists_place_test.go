package spaces

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/taskmodel"
)

// Ending a space whose lists were deleted leaves none of its tasks outside
// it: they are in its general, which closes with it, seen by no one, its
// members neither, until Restore brings it back, the task in it.
func TestEndingASpaceWhoseListsWentLeavesItsTasksInIt(t *testing.T) {
	t.Parallel()
	wk := spacesOpsWiki(t)
	spacesWriteSpace(t, wk, "dev", "members = alice:owns, @dev:writes\n")
	alice := access.AsUser("alice")
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.CreateListOp(ph, alice, "beds", false, false, "dev", ""); err != nil {
			t.Fatal(err)
		}
	})
	var task *access.Task
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		task = spacesNewTestTask(ph, t, wk, "alice", "Dig the zebrawombat bed", false, "list", "dev/beds")
	})
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.DeleteListOp(ph, alice, "dev/beds", "", false, "", ""); err != nil {
			t.Fatal(err)
		}
	})
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.DeleteListOp(ph, alice, "dev/general", "", false, "", ""); !spacesRefusedWith(err, refusal.RefusedInvalid) {
			t.Errorf("the space's general, which alice manages as she did beds, went with its tasks and no list named: %v", err)
		}
	})
	if _, err := spacesEndIt(t, wk, alice, "dev", SpacePagesDelete, "", ""); err != nil {
		t.Fatalf("not ended: %v", err)
	}
	for _, who := range []string{"frank", "bob", "alice"} {
		if got := spacesOpenByID(wk, who)[task.ID]; got != nil {
			t.Errorf("%s sees the ended space's task: %+v", who, got)
		}
	}
	if err := wk.RestoreSpaceOp(alice, "dev", spacesRestoreSpaceYes(wk, alice, "dev")); err != nil {
		t.Fatal(err)
	}
	got := spacesOpenByID(wk, "alice")[task.ID]
	if got == nil || got.Owner != taskmodel.SpaceOwner("dev") {
		t.Errorf("the task left the space: %+v", got)
	}
}
