package spaces

import (
	"errors"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/taskmodel"
)

// privateNameHomeNone: nothing was written for alice's private space name:
// no file of it in .zone/spaces/.
func privateNameHomeNone(t *testing.T, wk *spacesTestWiki, name string) {
	t.Helper()
	if there, err := wk.SpaceFileThere(privateSpaceFile("alice", name)); there || err != nil {
		t.Errorf("a private space's file %s: %v", name, err)
	}
}

// No private space is made named home, the name of the personal space,
// as typed in any case, and nothing is written; index is refused as
// before, with its own reason.
func TestAPrivateSpaceIsNeverMadeNamedHome(t *testing.T) {
	wk := spacesSpacesWiki(t)
	alice := access.AsUser("alice")
	for text, want := range map[string]string{
		"home":    `"home" can't be a private space's name: it is the name of your personal space.`,
		" Home ":  `"home" can't be a private space's name: it is the name of your personal space.`,
		"index":   `"index" can't be a private space's name: it is the name of its home page.`,
		"journal": "",
	} {
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			_, err := wk.MakePrivateSpaceOp(ph, alice, text, "")
			if want == "" && err != nil || want != "" && (err == nil || err.Error() != want) {
				t.Errorf("%q: %v", text, err)
			}
		})
	}
	privateNameHomeNone(t, wk, "home")
	privateNameHomeNone(t, wk, "index")
}

// A made space named home (or index), its one owner alice, is neither
// offered Make private nor made so: the refusal says why, the space stays
// as it is and no private space's file is written.
func TestAMadeSpaceNamedHomeIsNeverMadePrivate(t *testing.T) {
	alice := access.AsUser("alice")
	for name, want := range map[string]string{
		"home":  `"home" can't be a private space's name`,
		"index": `"index" can't be a private space's name`,
	} {
		wk := spacesSpacesWiki(t)
		spacesWriteSpace(t, wk, name, "title = Mine\nmembers = alice:owns\n")
		page := layouttest.Space(name, "beds.md")
		spacesByHand(t, wk, page, "# P\n")
		if wk.OffersMakePrivate(alice, name) || wk.MakePrivateYes(alice, name) != "" {
			t.Errorf("%s: offered", name)
		}
		if err := makePrivateNow(t, wk, alice, name); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
		if sp, _ := wk.Space(name); sp.Ended || !spacesThere(t, wk, page) {
			t.Errorf("%s: something moved or ended", name)
		}
		privateNameHomeNone(t, wk, name)
	}
}

// privateNameHomeRemoved: alice had a private space home with the list
// errands (one task, h1) and removed it, its question saying Only me
// brings it back: the lists the Remove kept are its marker.
func privateNameHomeRemoved(t *testing.T, ph shared.PagesHeld, wk *spacesTestWiki) {
	t.Helper()
	alice, homeOwner := access.AsUser("alice"), taskmodel.PrivateSpaceOwner("alice", "home")
	spacesWriteSpace(t, wk, "~alice/home", "title = Home\n")
	if _, err := wk.CreateListOp(ph, alice, "errands", true, false, "home", ""); err != nil {
		t.Fatal(err)
	}
	spacesWriteTasks(t, wk, homeOwner, &access.Task{ID: "h1", Title: "milk", List: "errands", Owner: homeOwner})
	var ask *shared.AskError
	if err := wk.RemovePrivateSpaceOp(ph, alice, "home", ""); !errors.As(err, &ask) || !strings.Contains(ask.Error(), "Make the space home again") {
		t.Fatalf("the question: %v", err)
	}
	if err := wk.RemovePrivateSpaceOp(ph, alice, "home", ask.Digest()); err != nil {
		t.Fatal(err)
	}
	if _, ok := wk.TaskLists(alice)["private/home/errands"]; ok {
		t.Fatal("errands still seen after the Remove")
	}
}

// Only me brings back alice's private space home she removed, with its
// list and task as they were, as Remove's question says it does. Her
// folder home holding pages alone is no space she had: Only me home is
// refused there, nothing written.
func TestOnlyMeBringsBackAPrivateSpaceHomeAlone(t *testing.T) {
	alice := access.AsUser("alice")
	t.Run("removed, with its lists", func(t *testing.T) {
		wk := spacesSpacesWiki(t)
		ph := sharedtest.HoldPages(t, wk)
		privateNameHomeRemoved(t, ph, wk)
		if _, err := wk.MakePrivateSpaceOp(ph, alice, "home", ""); err != nil {
			t.Fatal(err)
		}
		homeOwner := taskmodel.PrivateSpaceOwner("alice", "home")
		if _, ok := wk.TaskLists(alice)["private/home/errands"]; !ok || !wk.CanSeeTask(alice, &access.Task{Owner: homeOwner}) {
			t.Error("errands isn't back")
		}
	})
	t.Run("pages alone", func(t *testing.T) {
		wk := spacesSpacesWiki(t)
		spacesByHand(t, wk, layouttest.Own("alice", "home", "beds.md"), "# Beds\n")
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			if _, err := wk.MakePrivateSpaceOp(ph, alice, "home", ""); err == nil || !strings.Contains(err.Error(), `"home" can't be`) {
				t.Errorf("made: %v", err)
			}
		})
		privateNameHomeNone(t, wk, "home")
	})
}

// A Make private of alice's made space home that stopped after its file
// (before this name was refused: her private space home beside the empty
// made space) is offered and finished by Make private again: the space
// ends. Without that file her folder home holding pages tells no stop
// from a folder of hers: neither offered nor done, the space as it was;
// with the lists of a home she removed it says what is in the way, which
// Only me home clears.
func TestMakePrivateAgainFinishesAMadeSpaceHomeWithItsFile(t *testing.T) {
	alice := access.AsUser("alice")
	for name, c := range map[string]struct {
		before  func(t *testing.T, ph shared.PagesHeld, wk *spacesTestWiki)
		offered bool
		refused string
	}{
		"after the file": {func(t *testing.T, _ shared.PagesHeld, wk *spacesTestWiki) {
			spacesWriteSpace(t, wk, "~alice/home", "title = Mine\n")
		}, true, ""},
		"pages alone":        {func(*testing.T, shared.PagesHeld, *spacesTestWiki) {}, false, `"home" can't be`},
		"lists of a removed": {privateNameHomeRemoved, true, "a private space home you removed"},
	} {
		t.Run(name, func(t *testing.T) {
			wk := spacesSpacesWiki(t)
			wk.WithPagesLocked(func(ph shared.PagesHeld) { c.before(t, ph, wk) })
			spacesWriteSpace(t, wk, "home", "title = Mine\nmembers = alice:owns\n")
			spacesByHand(t, wk, layouttest.Own("alice", "home", "beds.md"), "# P\n")
			if wk.OffersMakePrivate(alice, "home") != c.offered {
				t.Errorf("offered %v", !c.offered)
			}
			err := makePrivateNow(t, wk, alice, "home")
			sp, _ := wk.Space("home")
			switch {
			case c.refused == "" && (err != nil || !sp.Ended || !wk.ownPrivateSpace(alice, "home")):
				t.Errorf("not finished: %v, ended %v", err, sp.Ended)
			case c.refused != "" && (err == nil || !strings.Contains(err.Error(), c.refused) || sp.Ended):
				t.Errorf("not refused: %v, ended %v", err, sp.Ended)
			}
			if c.refused == "" {
				return
			}
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				if _, err := wk.MakePrivateSpaceOp(ph, alice, "home", ""); (err == nil) != (name == "lists of a removed") {
					t.Errorf("Only me home: %v", err)
				}
			})
		})
	}
}
