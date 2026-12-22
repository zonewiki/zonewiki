package spaces

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
)

// reservedNameRefused: err says that no space may be called name, and no
// file of it was written.
func reservedNameRefused(t *testing.T, wk *spacesTestWiki, door, name string, err error) {
	t.Helper()
	if want := `"` + name + `" can't be a space's name: `; !spacesRefusedWith(err, refusal.RefusedInvalid) || !strings.HasPrefix(err.Error(), want) {
		t.Errorf("%s %s: %v, want %s…", door, name, err, want)
	}
	if there, err := wk.SpaceFileThere(name); there || err != nil {
		t.Errorf("%s %s: the space's file is there: %v", door, name, err)
	}
}

// No made space gets a name the format step and adopt refuse
// (place.ReservedSpaceNames), typed in any case: not on Spaces, not by the
// host, not by Share… of a private space.
func TestNoSpaceIsMadeOnAReservedName(t *testing.T) {
	alice := access.AsUser("alice")
	for _, name := range place.ReservedSpaceNames {
		wk := spacesSpacesWiki(t)
		_, err := wk.MakeSpaceOp(alice, name, "", nil)
		reservedNameRefused(t, wk, "Make a space", name, err)
		_, err = wk.MakeSpaceOnHost(" "+name+" ", entries(t, wk, "alice:owns"), false)
		reservedNameRefused(t, wk, "space add", name, err)
		_, err = wk.MakeSpaceOnHost(name, entries(t, wk, "alice:owns"), true)
		reservedNameRefused(t, wk, "space add --existing-folder", name, err)
		if !place.MakeablePrivateSpaceName(name) {
			continue // home: no private space's either, so none to share
		}
		// ~/alice/groups/ is a folder like any other: a private space may
		// have the name, and stays private.
		wk = spacesSpacesWiki(t)
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			if _, err := wk.MakePrivateSpaceOp(ph, alice, name, ""); err != nil {
				t.Fatalf("the private space %s: %v", name, err)
			}
		})
		wk.TakeSpacesNow()
		ph := sharedtest.HoldPages(t, wk)
		_, err = wk.SharePrivateOp(ph, alice, name, name, "", entries(t, wk, "bob:reads"), "")
		reservedNameRefused(t, wk, "Share…", name, err)
	}
}

// A space of a reserved name made before stays: its owner reads and
// writes its pages and changes its list and title.
func TestASpaceOfAReservedNameWorksAsBefore(t *testing.T) {
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	for _, name := range []string{"groups", "home"} {
		wk := spacesSpacesWiki(t)
		spacesWriteSpace(t, wk, name, "title = Old\nmembers = alice:owns\n")
		page := layouttest.Space(name, "beds")
		spacesByHand(t, wk, page+".md", "# Beds\n")
		if !wk.CanSee(alice, page) || !wk.CanWrite(alice, page) || wk.CanSee(bob, page) {
			t.Errorf("%s: alice sees %v, writes %v, bob sees %v", name, wk.CanSee(alice, page), wk.CanWrite(alice, page), wk.CanSee(bob, page))
		}
		if err := wk.SetSpaceMembers("alice", name, entries(t, wk, "alice:owns, bob:reads")); err != nil {
			t.Errorf("%s's list: %v", name, err)
		}
		if err := wk.SetSpaceTitle("alice", name, "New"); err != nil {
			t.Errorf("%s's title: %v", name, err)
		}
		sp := people.ReadSpace(filepath.Join(wk.Cfg.Data, ".zone", "spaces", name), name)
		if sp.Title != "New" || len(sp.Entries) != 2 {
			b, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, ".zone", "spaces", name))
			t.Errorf("%s's file: %s", name, b)
		}
	}
}

// Nor is it cut off from its past: made private by its sole owner, the
// space of a reserved name is shared back under it (shareTakesBack).
func TestASpaceOfAReservedNameIsTakenBack(t *testing.T) {
	alice := access.AsUser("alice")
	wk := spaceMoveWiki(t)
	spacesWriteSpace(t, wk, "groups", "title = Old\nmembers = alice:owns\n")
	spacesByHand(t, wk, "groups/beds.md", "# Beds\n")
	alice.Under = wk.LatestSettings()
	if err := makePrivateNow(t, wk, alice, "groups"); err != nil {
		t.Fatalf("Make private: %v", err)
	}
	if err := spaceMoveShare(t, wk, "groups"); err != nil {
		t.Fatalf("Share… back: %v", err)
	}
	if sp := people.ReadSpace(wk.StatePath(people.SpaceFilesDir, "groups"), "groups"); sp.Ended || !spacesThere(t, wk, "groups/beds.md") {
		t.Errorf("groups after the take-back: %+v", sp)
	}
}
