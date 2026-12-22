package spaces

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// privateHeldGit: wk with git on, so that a commit made under another
// wiki's lock would show as a new head.
func privateHeldGit(t *testing.T, wk *spacesTestWiki) *spacesTestWiki {
	t.Helper()
	storetest.GitOn(t, wk.Store)
	return wk
}

// Make private space of a folder with no plain list to rewrite (where
// nothing at the bottom asks for the lock) refuses another wiki's page
// lock by its own first check: no space file, no commit.
func TestMakePrivateSpaceRefusesAnotherWikisLock(t *testing.T) {
	t.Parallel()
	wk, other := privateHeldGit(t, spacesSpacesWiki(t)), spacesSpacesWiki(t)
	spacesWritePages(t, wk, layouttest.Private("alice", "shed", "index"), layouttest.Private("alice", "shed", "beds"))
	alice := access.AsUser("alice")
	head := storetest.HeadSHA(t, wk.Store, "~/alice/shed")
	_, err := wk.MakePrivateSpaceOp(sharedtest.HoldPages(t, other), alice, "shed", "The shed")
	if err == nil || !strings.HasPrefix(err.Error(), "MakePrivateSpaceOp: ") {
		t.Errorf("made under another wiki's lock, or not refused by its own first check: %v", err)
	}
	if wk.PrivateSpaceTitle(alice, "shed") != "" || spacesExists(t, wk, wk.StatePath(people.SpaceFilesDir, "~alice", "shed")) {
		t.Error("the private space's file written under another wiki's lock")
	}
	if now := storetest.HeadSHA(t, wk.Store, "~/alice/shed"); now != head {
		t.Errorf("committed under another wiki's lock: %s, was %s", now, head)
	}
}
