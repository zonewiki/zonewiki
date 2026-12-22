package spaces

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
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

// Closing a space, one with no pages too (the loft), and Make private of
// that one refuse another wiki's page lock, even with the yes to their
// question: both spaces stay as they were, nothing is written (not the
// private space's file, no commit), and Make private is refused by its
// own check, before it writes the private space's file.
func TestEndingOrMakingPrivateRefusesAnotherWikisLock(t *testing.T) {
	t.Parallel()
	wk, other := makePrivateWiki(t), makePrivateWiki(t)
	spacesWriteSpace(t, wk, "loft", "title = The loft\nmembers = alice:owns\n")
	alice := access.AsUser("alice")
	endYes := spacesEndSpaceYes(wk, alice, "shed")
	loftYes := spacesEndSpaceYes(wk, alice, "loft")
	privateYes := wk.MakePrivateYes(alice, "loft")
	head := storetest.HeadSHA(t, wk.Store, "shed")
	theirs := sharedtest.HoldPages(t, other)
	if err := wk.EndSpaceOp(theirs, alice, "shed", endYes); err == nil {
		t.Error("ended under another wiki's lock")
	}
	if err := wk.EndSpaceOp(theirs, alice, "loft", loftYes); err == nil {
		t.Error("ended the loft, which holds no pages, under another wiki's lock")
	}
	if err := wk.MakePrivateOp(theirs, alice, "loft", privateYes); err == nil || !strings.HasPrefix(err.Error(), "MakePrivateOp: ") {
		t.Errorf("made private under another wiki's lock, or not refused by MakePrivateOp's own check: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wk.Cfg.Data, ".zone", "spaces", "~alice", "loft")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the private space's file after the refusals: %v", err)
	}
	if now := storetest.HeadSHA(t, wk.Store, "shed"); now != head {
		t.Errorf("committed under another wiki's lock: %s, was %s", now, head)
	}
	wk.TakeSpacesNow()
	for _, name := range []string{"shed", "loft"} {
		if sp, ok := wk.Space(name); !ok || sp.Ended {
			t.Errorf("%s after the refusals: %+v %v", name, sp, ok)
		}
	}
}
