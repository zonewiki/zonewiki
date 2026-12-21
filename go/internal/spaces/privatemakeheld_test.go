package spaces

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// privateHeldGit: wk with git on, so that a commit made under another
// wiki's lock would show as a new head.
func privateHeldGit(t *testing.T, wk *spacesTestWiki) *spacesTestWiki {
	t.Helper()
	wk.Cfg.Caps.History = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	return wk
}

// Make private space of a folder with no plain list to rewrite (where
// nothing at the bottom asks for the lock) refuses another wiki's page
// lock by its own first check: no space file, no commit.
func TestMakePrivateSpaceRefusesAnotherWikisLock(t *testing.T) {
	t.Parallel()
	wk, other := privateHeldGit(t, spacesSpacesWiki(t)), spacesSpacesWiki(t)
	spacesWritePages(t, wk, layouttest.Own("alice", "shed/index"), layouttest.Own("alice", "shed/beds"))
	alice := access.AsUser("alice")
	head := storetest.HeadSHA(t, wk.Store, "~/alice/home")
	_, err := wk.MakePrivateSpaceOp(sharedtest.HoldPages(t, other), alice, "shed", "The shed")
	if err == nil || !strings.HasPrefix(err.Error(), "MakePrivateSpaceOp: ") {
		t.Errorf("made under another wiki's lock, or not refused by its own first check: %v", err)
	}
	if wk.PrivateSpaceTitle(alice, "shed") != "" || spacesExists(t, wk, wk.StatePath(people.SpaceFilesDir, "~alice", "shed")) {
		t.Error("the private space's file written under another wiki's lock")
	}
	if now := storetest.HeadSHA(t, wk.Store, "~/alice/home"); now != head {
		t.Errorf("committed under another wiki's lock: %s, was %s", now, head)
	}
}

// Share… of a private space, one with no pages (where no move asks for
// the lock) and one with pages, refuses another wiki's page lock by its
// own first check, even with the yes to its question: no made space, no
// line in .zone/spaces.log, the private space as it was, no commit.
func TestSharePrivateRefusesAnotherWikisLock(t *testing.T) {
	t.Parallel()
	for name, pages := range map[string][]string{"no pages": nil, "pages": {layouttest.Own("alice", "shed/index"), layouttest.Own("alice", "shed/beds")}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk, other := privateHeldGit(t, spacesSpacesWiki(t)), spacesSpacesWiki(t)
			spacesWritePages(t, wk, pages...)
			alice := access.AsUser("alice")
			entries := []people.SpaceEntry{{Who: "bob", Role: people.SpaceWrites}}
			var yes string
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				if _, err := wk.MakePrivateSpaceOp(ph, alice, "shed", "The shed"); err != nil {
					t.Fatal(err)
				}
				_, err := wk.SharePrivateOp(ph, alice, "shed", "barn", "", entries, "")
				yes = spacesAskDigest(t, err)
			})
			log, head := spacesFileText(t, wk, wk.StatePath(people.SpacesLogName)), storetest.HeadSHA(t, wk.Store, "~/alice/home")
			_, err := wk.SharePrivateOp(sharedtest.HoldPages(t, other), alice, "shed", "barn", "", entries, yes)
			if err == nil || !strings.HasPrefix(err.Error(), "SharePrivateOp: ") {
				t.Errorf("shared under another wiki's lock, or not refused by its own first check: %v", err)
			}
			wk.TakeSpacesNow()
			if _, ok := wk.Space("barn"); ok || wk.SpaceNameTaken("barn") {
				t.Error("a space made under another wiki's lock")
			}
			if now := spacesFileText(t, wk, wk.StatePath(people.SpacesLogName)); now != log {
				t.Errorf("spaces.log written under another wiki's lock: %q, was %q", now, log)
			}
			if wk.PrivateSpaceTitle(alice, "shed") != "The shed" {
				t.Error("the private space changed under another wiki's lock")
			}
			if now := storetest.HeadSHA(t, wk.Store, "~/alice/home"); now != head {
				t.Errorf("committed under another wiki's lock: %s, was %s", now, head)
			}
		})
	}
}
