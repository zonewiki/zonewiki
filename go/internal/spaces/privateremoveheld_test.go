package spaces

import (
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared/sharedtest"
)

// Remove of a private space refuses another wiki's page lock, even with
// the yes to its question: the space and its lists stay.
func TestRemovingAPrivateSpaceRefusesAnotherWikisLock(t *testing.T) {
	t.Parallel()
	wk, other := spacesSpacesWiki(t), spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	journalWithLists(t, ph, wk)
	alice := access.AsUser("alice")
	yes := removeYes(ph, wk, alice, "journal")
	if err := wk.RemovePrivateSpaceOp(sharedtest.HoldPages(t, other), alice, "journal", yes); err == nil {
		t.Error("removed under another wiki's lock")
	}
	if !slices.Contains(wk.TaskFiles.Owners(alice), journalOwner) {
		t.Error("the journal's lists are gone")
	}
}

// Ending a space (its pages deleted) and Make private of one with no
// pages (the loft) refuse another wiki's page lock, even with the yes to
// their question: both spaces stay as they were.
func TestEndingOrMakingPrivateRefusesAnotherWikisLock(t *testing.T) {
	t.Parallel()
	wk, other := makePrivateWiki(t), makePrivateWiki(t)
	spacesWriteSpace(t, wk, "loft", "title = The loft\nmembers = alice:owns\n")
	alice := access.AsUser("alice")
	endYes := spacesEndSpaceYes(wk, alice, "shed", SpacePagesDelete, "", "")
	privateYes := wk.MakePrivateYes(alice, "loft")
	theirs := sharedtest.HoldPages(t, other)
	if _, err := wk.EndSpaceOp(theirs, alice, "shed", SpacePagesDelete, "", "", endYes, false); err == nil {
		t.Error("ended under another wiki's lock")
	}
	if err := wk.MakePrivateOp(theirs, alice, "loft", privateYes); err == nil {
		t.Error("made private under another wiki's lock")
	}
	wk.TakeSpacesNow()
	for _, name := range []string{"shed", "loft"} {
		if sp, ok := wk.Space(name); !ok || sp.Ended {
			t.Errorf("%s after the refusals: %+v %v", name, sp, ok)
		}
	}
}
