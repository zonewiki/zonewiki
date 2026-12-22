package spaces

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/modetest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
)

// An archived space is read alone by its owner too: alice, its one entry,
// owning, manages it but writes nothing there, so Make private, which
// ends it, is refused, not asked: of one holding pages (whose move is
// refused too), and of an empty one, where no move refuses it.
func TestMakePrivateIsRefusedForAnArchivedSpace(t *testing.T) {
	wk := makePrivateWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	spacesWriteSpace(t, wk, "attic", "title = The attic\nmembers = alice:owns\n")
	alice := access.AsUser("alice")
	for _, name := range []string{"shed", "attic"} {
		if err := wk.SpaceArchiveOp(alice, name, true); err != nil {
			t.Fatal(err)
		}
		if err := wk.MakePrivateOp(ph, alice, name, ""); !spacesRefusedWith(err, refusal.RefusedReadOnly) || wk.MakePrivateYes(alice, name) != "" {
			t.Errorf("%s, archived: %v", name, err)
		}
	}
}

// A member list with an entry that can't be read may name someone else:
// alice, the one entry read, owning, isn't alone in it for Make private.
func TestMakePrivateIsRefusedWhereAnEntryCantBeRead(t *testing.T) {
	wk := makePrivateWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns, bob:frobs\n")
	if sp, _ := wk.Space("shed"); len(sp.Unread) != 1 || len(sp.Entries) != 1 {
		t.Fatalf("the list as read: %+v", sp)
	}
	alice := access.AsUser("alice")
	if err := wk.MakePrivateOp(ph, alice, "shed", ""); !spacesRefusedWith(err, refusal.RefusedConflict) || wk.MakePrivateYes(alice, "shed") != "" {
		t.Errorf("an unread entry beside alice: %v", err)
	}
}

// A private space is retitled only by its user through a connection that
// may make private spaces: one that only reads, or isn't given Private,
// finds no such space, and the title stays.
func TestAPrivateSpaceIsRetitledOnlyWhereItsUserMayMakeOne(t *testing.T) {
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	if _, err := wk.MakePrivateSpaceOp(ph, access.AsUser("alice"), "papers", "Papers"); err != nil {
		t.Fatal(err)
	}
	for _, who := range []access.Asker{spacesReadOnly("alice"), {Name: "alice", NoPrivate: true}} {
		if err := wk.PrivateSpaceTitleOp(who, "papers", "Changed"); !errors.Is(err, refusal.ErrNotFound) {
			t.Errorf("%+v: %v", who, err)
		}
	}
	if got := wk.PrivateSpaceTitle(access.AsUser("alice"), "papers"); got != "Papers" {
		t.Errorf("its title: %q", got)
	}
}

// A removed-users file Zonewiki can't read (here a folder, or text that
// isn't a list of names) may name anyone: a sign-up takes no name then.
func TestASignupNameIsTakenWhileTheRemovedUsersFileCantBeRead(t *testing.T) {
	for _, broken := range []string{"folder", "text", "null"} {
		wk := testSpaces(t, nil)
		if wk.userNameHasHistory("carol") {
			t.Fatal("carol is taken in a new wiki")
		}
		var err error
		if broken == "folder" {
			err = os.MkdirAll(wk.removedUsersPath(), 0o700)
		} else if broken == "null" {
			err = os.WriteFile(wk.removedUsersPath(), []byte("null\n"), 0o600)
		} else {
			err = os.WriteFile(wk.removedUsersPath(), []byte("carol, maybe\n"), 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
		if !wk.userNameHasHistory("carol") {
			t.Errorf("%s: a file that can't be read names no one", broken)
		}
	}
}

// A folder of Zonewiki's state that can't be searched (where modes hold)
// may hold what a removed user left there: carol's seen marks, her watch
// file or her drafts. A sign-up takes no name then, as it takes none
// where the file is seen.
func TestASignupNameIsTakenWhileItsSeenMarksCantBeLookedAt(t *testing.T) {
	if !modetest.FolderModeHolds(t) {
		t.Skip("this process searches a folder past its mode")
	}
	for _, what := range []string{"seen", "watch", "drafts"} {
		t.Run(what, func(t *testing.T) {
			wk := testSpaces(t, nil)
			dir, p := wk.LeftDraftsDir(), filepath.Join(wk.LeftDraftsDir(), "carol", "plan.json")
			if what == "seen" {
				p = wk.SeenPath("carol")
				dir = filepath.Dir(p)
			} else if what == "watch" {
				p = wk.WatchPath("carol")
				dir = filepath.Dir(p)
			}
			nameTakenWrite(t, p, "{}")
			if !wk.userNameHasHistory("carol") {
				t.Fatal("carol is free while what she left is seen")
			}
			nameTakenLock(t, dir)
			if !wk.userNameHasHistory("carol") {
				t.Error("carol is free to a stranger while her folder can't be searched")
			}
		})
	}
}

// A closed space is no space to a user of the wiki who may not reopen it:
// frank, never in it, and bob, a member, are told none is there, as for a
// name no space has, not that it is closed; alice, its owner, and dana, an
// admin, are told it is. Its owner owns it no longer, so marks it listed no
// more.
func TestAnEndedSpaceIsNotFoundForWhoWasntInIt(t *testing.T) {
	wk := spacesOpsWiki(t)
	alice := access.AsUser("alice")
	if !wk.OwnsSpace(alice, "garden") {
		t.Fatal("alice doesn't own the garden")
	}
	if err := spacesEndIt(t, wk, alice, "garden"); err != nil {
		t.Fatal(err)
	}
	for _, who := range []string{"frank", "bob"} {
		if err := wk.SpaceTitleOp(access.AsUser(who), "garden", "Mine"); !errors.Is(err, refusal.ErrNotFound) {
			t.Errorf("%s: %v", who, err)
		}
	}
	for _, who := range []string{"dana", "alice"} {
		if err := wk.SpaceTitleOp(access.AsUser(who), "garden", "Mine"); !spacesRefusedWith(err, refusal.RefusedReadOnly) {
			t.Errorf("%s: %v", who, err)
		}
	}
	if wk.OwnsSpace(alice, "garden") {
		t.Error("alice owns the ended garden")
	}
	if err := wk.SpaceListedOp(alice, "garden", true); err == nil {
		t.Error("alice marked the ended garden listed")
	}
}
