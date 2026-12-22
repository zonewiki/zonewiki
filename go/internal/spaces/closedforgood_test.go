package spaces

import (
	"errors"
	"os"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
)

// closedForGood: the file of shed closed for good, as a wiki from before
// may have one: its first commit beside, which nothing reads.
const closedForGood = "title = The shed\nmembers = alice:owns\nended = private\nrepo = 0123456789abcdef0123456789abcdef01234567\n"

// shedWiki: spacesWiki with the space shed, alice its one entry,
// owning, holding the page beds, which plan in it and alice's notes in
// her personal space link to.
func shedWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := spacesSpacesWiki(t)
	spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns\n")
	for rel, text := range map[string]string{layouttest.Space("shed", "beds.md"): "# P\n", layouttest.Space("shed", "plan.md"): "# Plan\n\n[[/shed/beds]]\n",
		layouttest.Own("alice", "notes.md"): "# Notes\n\n[[/shed/beds]]\n"} {
		spacesByHand(t, wk, rel, text)
	}
	return wk
}

// A space closed for good (ended = private) is never reopened nor changed,
// by its owner, an admin or the host, a yes to the question of an old
// reading of it too, refused with why.
func TestASpaceClosedForGoodIsNeverReopenedNorChanged(t *testing.T) {
	wk := shedWiki(t)
	spacesWriteSpace(t, wk, "shed", closedForGood)
	path := wk.StatePath(people.SpaceFilesDir, "shed")
	before, _ := spacesReadFile(t, wk, path)
	for _, who := range []string{"alice", "dana"} {
		u := access.AsUser(who)
		if wk.RestoresSpace(u, "shed") {
			t.Errorf("%s restores it", who)
		}
		for _, yes := range []string{"", spacesRestoreSpaceYes(wk, access.AsUser("dana"), "shed")} {
			if err := wk.RestoreSpaceOp(u, "shed", yes); err == nil || !strings.Contains(err.Error(), "is closed for good: it can't be reopened, and nothing in it changes") {
				t.Errorf("%s restores it: %v", who, err)
			}
		}
		changes := map[string]error{
			"members": wk.SpaceMembersOp(u, "shed", []people.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}, {Who: "bob", Role: people.SpaceWrites}}, ""),
			"title":   wk.SpaceTitleOp(u, "shed", "Yard"),
			"listed":  wk.SpaceListedOp(u, "shed", true),
			"archive": wk.SpaceArchiveOp(u, "shed", true),
		}
		for what, err := range changes {
			if err == nil || !strings.Contains(err.Error(), "is closed for good: it can't be reopened, and nothing in it changes") {
				t.Errorf("%s changes its %s: %v", who, what, err)
			}
		}
	}
	if err := errors.Join(wk.SpaceMembersOnHost("shed", []people.SpaceEntry{{Who: "bob", Role: people.SpaceWrites}}, nil), wk.SpaceTitleOnHost("shed", "Yard")); err == nil {
		t.Error("the host changes it")
	}
	if after, _ := spacesReadFile(t, wk, path); string(after) != string(before) {
		t.Errorf("its file changed: %q", after)
	}
}

// A write to a space closed for good is refused with words that don't
// offer to reopen it (WriteRefused).
func TestAWriteToASpaceClosedForGoodOffersNoReopening(t *testing.T) {
	wk := shedWiki(t)
	spacesWriteSpace(t, wk, "shed", closedForGood)
	sp, _ := wk.spaceOf("shed")
	got := wk.WriteRefused(access.AsUser("alice"), access.SpacePlace("shed")).String()
	if want := msgSpaceEndedPrivate.With(sp.Title).String(); got != want {
		t.Errorf("alice is told %q, want %q", got, want)
	}
}

// Restore checks ended = private under the file's lock too: a file that
// says so once the space was read as restorable refuses it.
func TestReopenRefusesASpaceClosedForGoodMeanwhile(t *testing.T) {
	wk := shedWiki(t)
	spacesWriteSpace(t, wk, "shed", "members = alice:owns\nended = yes\n")
	yes := spacesRestoreSpaceYes(wk, access.AsUser("dana"), "shed")
	if err := os.WriteFile(wk.StatePath(people.SpaceFilesDir, "shed"), []byte("members = alice:owns\nended = private\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := wk.RestoreSpaceOp(access.AsUser("dana"), "shed", yes); err == nil || !strings.Contains(err.Error(), "is closed for good: it can't be reopened, and nothing in it changes") {
		t.Errorf("restored: %v", err)
	}
}

// An old ended file (ended = yes) is restored as before; one whose ended
// names no state can't be read, and is restored by no one; private is read
// in any case; the main space never ends; an import keeps ended = private.
func TestEndedPrivateIsReadStrictly(t *testing.T) {
	wk := shedWiki(t)
	spacesWriteSpace(t, wk, "shed", "members = alice:owns\nended = privat\n")
	if sp, _ := wk.spaceOf("shed"); sp.Broken == "" || wk.RestoresSpace(access.AsUser("dana"), "shed") || wk.RestoreSpaceOp(access.AsUser("dana"), "shed", spacesRestoreSpaceYes(wk, access.AsUser("dana"), "shed")) == nil {
		t.Errorf("a word that is no state is read loosely: %+v", sp)
	}
	spacesWriteSpace(t, wk, "shed", "members = alice:owns\nended = yes\n")
	if err := wk.RestoreSpaceOp(access.AsUser("dana"), "shed", spacesRestoreSpaceYes(wk, access.AsUser("dana"), "shed")); err != nil {
		t.Errorf("an old ended file isn't restored: %v", err)
	}
	for _, word := range []string{"Private", "PRIVATE"} {
		if sp := people.ParseSpace("shed", "members = alice:owns\nended = "+word+"\n"); sp.Broken != "" || !sp.Ended || !sp.EndedPrivate {
			t.Errorf("ended = %s: %+v", word, sp)
		}
	}
	if sp := people.ParseSpace(place.MainSpaceFile, "members = alice:owns\nended = private\n"); sp.Ended || sp.EndedPrivate {
		t.Errorf("the main space ended: %+v", sp)
	}
	in := ImportedSpaceFile("shed", "members = alice:owns\nended = private\n", wk.Settings())
	out, why := in.Text, in.Why
	if why != "" || !strings.Contains(out, "ended = private") || strings.Contains(out, "ended = yes") {
		t.Errorf("imported: %q %s", out, why)
	}
}

// The name of a space closed for good stays taken, in any way a space is
// made; to a member and a stranger there is no such space.
func TestASpaceClosedForGoodKeepsItsNameAndIsToldToFew(t *testing.T) {
	wk := shedWiki(t)
	spacesWriteSpace(t, wk, "shed", strings.Replace(closedForGood, "alice:owns", "alice:owns, bob:writes", 1))
	if !wk.SpaceNameTaken("shed") {
		t.Error("its name is free")
	}
	if _, err := wk.MakeSpaceOp(access.AsUser("alice"), "shed", "", nil); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("made anew: %v", err)
	}
	if _, err := wk.MakeSpaceOnHost("shed", entries(t, wk, "alice:owns"), true); err == nil {
		t.Error("made anew by the host")
	}
	for who, told := range map[string]bool{"alice": true, "dana": true, "bob": false, "frank": false} {
		u := access.AsUser(who)
		_, _, manage := wk.spaceToManage(u, "shed")
		for what, err := range map[string]error{"manage": manage, "reopen": wk.RestoreSpaceOp(u, "shed", "")} {
			if told && !spacesRefusedWith(err, refusal.RefusedReadOnly) || !told && !errors.Is(err, refusal.ErrNotFound) {
				t.Errorf("%s, %s: %v, told %v", who, what, err, told)
			}
		}
	}
}

// While a change of the settings waits, who owns a space closed for good
// under one of the two settings only (through a group) isn't told of it
// (toldForGood): to them there is no such space.
func TestClosedForGoodIsToldUnderBothSettings(t *testing.T) {
	in, out := userSection("bob", "groups = dev\n"), userSection("bob", "")
	for what, c := range map[string]struct{ now, after string }{"left in the change": {in, out}, "joined in the change": {out, in}} {
		wk, path := heldWiki(t)
		alice := userSection("alice", "")
		spacesWriteSpace(t, wk, "recipes", "members = alice:owns, @dev:owns\nended = private\n")
		bob := access.AsUser("bob")
		writeSettings(t, wk, path, alice+in)
		if err := wk.RestoreSpaceOp(bob, "recipes", ""); !spacesRefusedWith(err, refusal.RefusedReadOnly) {
			t.Fatalf("bob, an owner, is told %v", err)
		}
		writeSettings(t, wk, path, alice+c.now)
		whileHeld(t, wk, func() { writeSettings(t, wk, path, alice+c.after+"\n") }, func() {
			_, _, manage := wk.spaceToManage(bob, "recipes")
			for op, err := range map[string]error{"manage": manage, "reopen": wk.RestoreSpaceOp(bob, "recipes", "")} {
				if !errors.Is(err, refusal.ErrNotFound) {
					t.Errorf("%s, %s: %v", what, op, err)
				}
			}
		})
	}
}
