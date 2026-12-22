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

// privateNameRemoved: alice's private space papers, with the list errands
// and its task, made and removed.
func privateNameRemoved(t *testing.T, ph shared.PagesHeld, wk *spacesTestWiki) {
	t.Helper()
	alice, owner := access.AsUser("alice"), taskmodel.PrivateSpaceOwner("alice", "papers")
	spacesWriteSpace(t, wk, "~alice/papers", "title = Papers\n")
	if _, err := wk.CreateListOp(ph, alice, "errands", true, false, "papers", ""); err != nil {
		t.Fatal(err)
	}
	spacesWriteTasks(t, wk, owner, &access.Task{ID: "h1", Title: "milk", List: "errands", Owner: owner})
	var ask *shared.AskError
	if err := wk.RemovePrivateSpaceOp(ph, alice, "papers", ""); !errors.As(err, &ask) || !strings.Contains(ask.Error(), "Make the space papers again") {
		t.Fatalf("the question: %v", err)
	}
	if err := wk.RemovePrivateSpaceOp(ph, alice, "papers", ask.Digest()); err != nil {
		t.Fatal(err)
	}
	if _, ok := wk.TaskLists(alice)["private/papers/errands"]; ok {
		t.Fatal("errands still seen after the Remove")
	}
}

// Only me brings back a private space alice removed, with its list and
// task as they were, as Remove's question says it does. home is her
// personal space's name, never a private space's: Only me home is refused,
// nothing written, her own lists there no mark of one removed.
func TestOnlyMeBringsBackAPrivateSpaceSheRemoved(t *testing.T) {
	alice := access.AsUser("alice")
	t.Run("removed, with its lists", func(t *testing.T) {
		wk := spacesSpacesWiki(t)
		ph := sharedtest.HoldPages(t, wk)
		privateNameRemoved(t, ph, wk)
		if _, err := wk.MakePrivateSpaceOp(ph, alice, "papers", ""); err != nil {
			t.Fatal(err)
		}
		owner := taskmodel.PrivateSpaceOwner("alice", "papers")
		if _, ok := wk.TaskLists(alice)["private/papers/errands"]; !ok || !wk.CanSeeTask(alice, &access.Task{Owner: owner}) {
			t.Error("errands isn't back")
		}
		if got := wk.FindTasks(alice, "h1"); len(got) != 1 || got[0].Owner != owner || got[0].List != "errands" {
			t.Errorf("its task: %+v", got)
		}
	})
	t.Run("home", func(t *testing.T) {
		wk := spacesSpacesWiki(t)
		spacesByHand(t, wk, layouttest.Own("alice", "beds.md"), "# Beds\n")
		// Her own list and task, in ~/alice/home: no lists of a removed home.
		own := taskmodel.UserOwner("alice")
		spacesWriteTasks(t, wk, own, &access.Task{ID: "h2", Title: "seeds", List: "garden", Owner: own})
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			if _, err := wk.MakePrivateSpaceOp(ph, alice, "home", ""); err == nil || !strings.Contains(err.Error(), `"home" can't be`) {
				t.Errorf("made: %v", err)
			}
		})
		privateNameHomeNone(t, wk, "home")
	})
}
