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
