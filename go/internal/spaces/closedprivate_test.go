package spaces

import (
	"errors"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// closedPrivateRefuses: with alice's private space shed closed beside her
// made space shed, no operation takes the closed one's name or changes it.
func closedPrivateRefuses(t *testing.T) {
	t.Helper()
	wk := shedWiki(t)
	alice := access.AsUser("alice")
	text := "title = Quillwort\nended = yes\n"
	spacesWriteSpace(t, wk, "~alice/shed", text)
	ph := sharedtest.HoldPages(t, wk)
	if _, err := wk.MakePrivateSpaceOp(ph, alice, "shed", "Again"); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("Only me of the closed space's name: %v", err)
	}
	for what, err := range map[string]error{"Close": wk.EndSpaceOp(ph, alice, "~alice/shed", ""), "a title": wk.PrivateSpaceTitleOp(alice, "shed", "Again")} {
		if err == nil || err.Error() != msgSpaceEndedClosed.With("Quillwort").String() {
			t.Errorf("%s of it: %v", what, err)
		}
	}
	if got, there, err := wk.ReadSpaceFile("~alice/shed"); got != text || !there || err != nil {
		t.Errorf("its file is changed: %q %v %v", got, there, err)
	}
}

// Nothing takes the name of a closed private space, changes it or closes
// it again: its user is told that it is closed.
func TestAClosedPrivateSpaceKeepsItsNameAndIsLeftAlone(t *testing.T) { closedPrivateRefuses(t) }

// The same on SQLite.
func TestOnSQLiteAClosedPrivateSpaceKeepsItsNameAndIsLeftAlone(t *testing.T) {
	if !storetest.KeptWhole() {
		t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
	}
	closedPrivateRefuses(t)
}

// A space deleted for good is listed to nobody, an admin neither, is
// restored, changed and named by no one, and its name stays taken.
func TestAnErasedSpaceIsToEveryOneANameAlone(t *testing.T) {
	wk := shedWiki(t)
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
	for what, err := range map[string]error{"restore": restoreLocked(wk, alice, "attic", ""), "title on the host": wk.SpaceTitleOnHost("attic", "X"),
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
