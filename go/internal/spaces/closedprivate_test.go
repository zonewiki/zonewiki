package spaces

import (
	"errors"
	"os"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
)

// closedPrivateRefuses: with alice's private space shed closed beside her
// made space shed, no operation takes the closed one's name or changes it.
func closedPrivateRefuses(t *testing.T) {
	t.Helper()
	wk := makePrivateWiki(t)
	alice := access.AsUser("alice")
	text := "title = Quillwort\nended = yes\n"
	spacesWriteSpace(t, wk, "~alice/shed", text)
	if err := makePrivateNow(t, wk, alice, "shed"); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("Make private onto the closed space's name: %v", err)
	}
	if sp, _ := wk.Space("shed"); sp.Ended {
		t.Error("Make private ended the made space")
	}
	ph := sharedtest.HoldPages(t, wk)
	if _, err := wk.MakePrivateSpaceOp(ph, alice, "shed", "Again"); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("Only me of the closed space's name: %v", err)
	}
	_, share := wk.SharePrivateOp(ph, alice, "shed", "attic", "", []people.SpaceEntry{{Who: "bob", Role: people.SpaceReads}}, "")
	_, none := wk.SharePrivateOp(ph, alice, "nosuch", "attic", "", []people.SpaceEntry{{Who: "bob", Role: people.SpaceReads}}, "")
	var ask *shared.AskError
	if share == nil || none == nil || errors.As(share, &ask) || share.Error() != strings.ReplaceAll(none.Error(), "nosuch", "shed") {
		t.Errorf("Share… of it: %v, of none: %v", share, none)
	}
	if err := wk.RemovePrivateSpaceOp(ph, alice, "shed", ""); !errors.Is(err, refusal.ErrNotFound) {
		t.Errorf("Remove of it: %v", err)
	}
	if got, there, err := wk.ReadSpaceFile("~alice/shed"); got != text || !there || err != nil {
		t.Errorf("its file is changed: %q %v %v", got, there, err)
	}
}

// Nothing takes the name of a closed private space, shares it, renames it
// or removes it: to every operation it isn't there but for its name.
func TestAClosedPrivateSpaceKeepsItsNameAndIsLeftAlone(t *testing.T) { closedPrivateRefuses(t) }

// The same on SQLite.
func TestOnSQLiteAClosedPrivateSpaceKeepsItsNameAndIsLeftAlone(t *testing.T) {
	if store.OpenerInUse() == nil {
		t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
	}
	closedPrivateRefuses(t)
}

// A move whose intent is open when the private space's file turns out
// closed (written by hand meanwhile) goes no further: a start neither
// makes the made space private onto the closed one nor shares it.
func TestAMoveStopsAtAClosedPrivateSpace(t *testing.T) {
	for _, c := range []struct {
		name, file, want string
		move             func(t *testing.T, wk *spacesTestWiki) error
	}{
		{"make private", "~alice/dev", "has a closed private space dev", spaceMoveMakePrivate},
		{"share", "~alice/garden", "is closed, or its file can't be read", func(t *testing.T, wk *spacesTestWiki) error { return spaceMoveShare(t, wk, "garden") }},
	} {
		t.Run(c.name, func(t *testing.T) {
			wk := spaceMoveWiki(t)
			stop := errors.New("stopped by the test")
			spacesSet(t, &spaceMoving, func(string) error { return stop })
			if err := c.move(t, wk); !errors.Is(err, stop) {
				t.Fatalf("the move: %v", err)
			}
			spacesWriteSpace(t, wk, c.file, "title = Q\nended = yes\n")
			if c.name == "share" { // as before its files were written
				if err := os.Remove(wk.Store.StatePath(people.SpaceFilesDir, "garden")); err != nil {
					t.Fatal(err)
				}
			}
			open, err := wk.OpenSpaceIntents()
			if err != nil || len(open) != 1 {
				t.Fatalf("open: %+v, %v", open, err)
			}
			h, err := wk.LockSettings()
			if err != nil {
				t.Fatal(err)
			}
			defer h.Unlock()
			if err := wk.spaceFilesJudged(h, open[0]); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("judged: %v", err)
			}
		})
	}
}

// A space deleted for good is listed to nobody, an admin neither, is
// restored, changed and named by no one, and its name stays taken.
func TestAnErasedSpaceIsToEveryOneANameAlone(t *testing.T) {
	wk := makePrivateWiki(t)
	spacesWriteSpace(t, wk, "attic", "ended = erased\n")
	alice := access.AsUser("alice")
	admin := *wk.Settings().Users["alice"]
	admin.Role = "admin"
	wk.Settings().Users["alice"] = &admin
	if !wk.Settings().IsAdmin("alice") {
		t.Fatal("alice is no admin")
	}
	for _, sp := range append(wk.EndedSpaces(&shared.Req{User: alice}), wk.EverySpace(&shared.Req{User: alice})...) {
		if sp.Name == "attic" {
			t.Errorf("listed: %+v", sp)
		}
	}
	if wk.RestoresSpace(alice, "attic") || wk.ManagesSpace(alice, "attic") {
		t.Error("restored or managed by an admin")
	}
	for what, err := range map[string]error{"restore": wk.RestoreSpaceOp(alice, "attic", ""), "title on the host": wk.SpaceTitleOnHost("attic", "X"),
		"members on the host": wk.SpaceMembersOnHost("attic", nil, nil)} {
		if !errors.Is(err, refusal.ErrNotFound) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if _, _, err := wk.spaceToManage(alice, "attic"); !errors.Is(err, refusal.ErrNotFound) {
		t.Errorf("managed: %v", err)
	}
	if !wk.SpaceNameTaken("attic") {
		t.Error("its name is free")
	}
}
