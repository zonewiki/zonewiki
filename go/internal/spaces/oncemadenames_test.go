package spaces

import (
	"errors"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// onceMadeReads: whether each user reads a message naming list as
// written.
func onceMadeReads(t *testing.T, wk *spacesTestWiki, when, list string, want map[string]bool) {
	t.Helper()
	msg := "Rename #" + list + " to x"
	for user, shown := range want {
		if got := wk.HideNames(access.AsUser(user), msg, nil); (got == msg) != shown {
			t.Errorf("%s: %s reads %q (shown: want %v)", when, user, got, shown)
		}
	}
}

// onceMadeWiki: makePrivateWiki, its space shed with the list attic.
func onceMadeWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := makePrivateWiki(t)
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.CreateListOp(ph, access.AsUser("alice"), "attic", false, false, "shed", ""); err != nil {
			t.Fatal(err)
		}
	})
	return wk
}

// The names of a made space's lists stay hidden from who wasn't in it
// when Make private makes it alice's alone; when she removes the private
// space (its files stay) they are no one's; and a name no list has is
// read all along.
func TestMakePrivateKeepsTheListNamesHidden(t *testing.T) {
	wk := onceMadeWiki(t)
	onceMadeReads(t, wk, "made", "attic", map[string]bool{"alice": true, "bob": false})
	if err := makePrivateNow(t, wk, access.AsUser("alice"), "shed"); err != nil {
		t.Fatal(err)
	}
	onceMadeReads(t, wk, "made private", "attic", map[string]bool{"alice": true, "bob": false})
	onceMadeReads(t, wk, "made private", "nolist", map[string]bool{"alice": true, "bob": true})
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		alice := access.AsUser("alice")
		if err := wk.RemovePrivateSpaceOp(ph, alice, "shed", removeYes(ph, wk, alice, "shed")); err != nil {
			t.Fatal(err)
		}
	})
	onceMadeReads(t, wk, "removed", "attic", map[string]bool{"alice": false, "bob": false})
	onceMadeReads(t, wk, "removed", "nolist", map[string]bool{"alice": true, "bob": true})
}

// alice removed after Make private: her name leaves the ended file, and
// the names stay hidden all the same, no other message with them; so too
// once an alice is added again, as every private space of the name counts.
func TestARemovedUsersOnceMadeListNamesStayHidden(t *testing.T) {
	wiki := spaceMoveWiki
	if store.OpenerInUse() != nil {
		wiki = spaceMoveSQLiteWiki
	}
	wk := wiki(t)
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.CreateListOp(ph, access.AsUser("alice"), "attic", false, false, "dev", ""); err != nil {
			t.Fatal(err)
		}
	})
	if err := spaceMoveMakePrivate(t, wk); err != nil {
		t.Fatal(err)
	}
	onceMadeReads(t, wk, "made private", "attic", map[string]bool{"alice": true, "bob": false})
	for _, c := range []struct {
		when   string
		change func(f *settingsfile.File)
	}{
		{"alice removed", func(f *settingsfile.File) { f.RemoveUser("alice") }},
		{"alice added again", func(f *settingsfile.File) {
			f.Set("alice", "password", people.HashPassword("new"))
			f.Set("alice", "role", "editor")
		}},
	} {
		if err := wk.ChangeSettings("bob", func(f *settingsfile.File) error { c.change(f); return nil }); err != nil {
			t.Fatal(err)
		}
		if sp := wk.ReadSpace("dev"); !sp.EndedPrivate || len(sp.Entries) != 0 {
			t.Fatalf("%s: dev's file: %+v", c.when, sp)
		}
		onceMadeReads(t, wk, c.when, "attic", map[string]bool{"bob": false})
		onceMadeReads(t, wk, c.when, "nolist", map[string]bool{"bob": true})
	}
}

// onceMadeStopped: move, a space's, stopped once its folder is moved,
// before any space's file.
func onceMadeStopped(t *testing.T, move func() error) {
	t.Helper()
	stop := errors.New("stopped by the test")
	spaceMoving = func(stage string) error {
		if stage == store.SpaceStageFiles {
			return stop
		}
		return nil
	}
	err := move()
	spaceMoving = nil
	if err == nil || !strings.Contains(err.Error(), stop.Error()) {
		t.Fatalf("the move: %v, want the stop", err)
	}
}

// While Make private stands between its rename and its files, no message
// with "#" is read, and once a start finished it the names are alice's.
func TestAStoppedMakePrivateHidesTheListNames(t *testing.T) {
	wk := onceMadeWiki(t)
	onceMadeStopped(t, func() error { return makePrivateNow(t, wk, access.AsUser("alice"), "shed") })
	onceMadeReads(t, wk, "stopped", "attic", map[string]bool{"alice": false, "bob": false})
	wk.WithPagesLocked(wk.FinishSpaceMove)
	onceMadeReads(t, wk, "finished", "attic", map[string]bool{"alice": true, "bob": false})
}

// Share…'s take-back stopped at its files hides the names from all; done,
// they are the new members'. SQLite refuses to take back, having no
// repository to know the space by, and the names stay as they were.
func TestAStoppedTakeBackHidesTheListNames(t *testing.T) {
	wk := onceMadeWiki(t)
	if err := makePrivateNow(t, wk, access.AsUser("alice"), "shed"); err != nil {
		t.Fatal(err)
	}
	if store.OpenerInUse() != nil {
		err := spaceMoveShare(t, wk, "shed")
		if ref, ok := refusal.RefusalOf(err); !ok || ref.Kind != refusal.RefusedExists {
			t.Fatalf("taken back: %v", err)
		}
		onceMadeReads(t, wk, "refused", "attic", map[string]bool{"alice": true, "bob": false})
		return
	}
	onceMadeStopped(t, func() error { return spaceMoveShare(t, wk, "shed") })
	onceMadeReads(t, wk, "stopped", "attic", map[string]bool{"alice": false, "bob": false})
	wk.WithPagesLocked(wk.FinishSpaceMove)
	onceMadeReads(t, wk, "finished", "attic", map[string]bool{"alice": true, "bob": false})
}

// Make private again carries the lists one by one before the made space's
// file says it ended: their names stay hidden from who wasn't in it at
// each list, once it stopped partway, with the private space removed
// then, and once it is done.
func TestAMakePrivateAgainStoppedPartwayHidesTheListNames(t *testing.T) {
	alice := access.AsUser("alice")
	hidden := func(wk *spacesTestWiki, when string) {
		t.Helper()
		for _, l := range []string{"later", "todo"} {
			onceMadeReads(t, wk, when, l, map[string]bool{"bob": false})
		}
		onceMadeReads(t, wk, when, "nolist", map[string]bool{"bob": true})
	}
	for _, removed := range []bool{false, true} {
		wk := shedWithLists(t)
		if err := makePrivateResumeStopAt(t, wk, 3); err == nil {
			t.Fatal("Make private again wasn't stopped")
		}
		if wk.TaskFiles.ReadLists(shedPrivate).Find("later") == nil || wk.TaskFiles.ReadLists(shedOwner).Find("todo") == nil {
			t.Fatal("not stopped with later carried and todo not")
		}
		hidden(wk, "stopped")
		onceMadeReads(t, wk, "stopped", "later", map[string]bool{"alice": true})
		if removed {
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				if err := wk.RemovePrivateSpaceOp(ph, alice, "shed", removeYes(ph, wk, alice, "shed")); err != nil {
					t.Fatal(err)
				}
			})
			hidden(wk, "stopped, the private space removed")
			continue
		}
		carried := 0
		listCarrying = func(string) { carried++; hidden(wk, "at a list") }
		err := makePrivateNow(t, wk, alice, "shed")
		listCarrying = nil
		if err != nil || carried == 0 {
			t.Fatalf("made private again: %v, %d lists", err, carried)
		}
		hidden(wk, "made private again")
		onceMadeReads(t, wk, "made private again", "todo", map[string]bool{"alice": true})
	}
}

// A made space whose Make private again stopped partway, then handed on
// to bob alone or ended with End: the lists carried into alice's private
// space keep their names hidden from who wasn't in it.
func TestAStoppedMakePrivateHandedOnOrEndedHidesTheListNames(t *testing.T) {
	alice := access.AsUser("alice")
	for when, change := range map[string]func(wk *spacesTestWiki) error{
		"handed to bob": func(wk *spacesTestWiki) error {
			bobs := []people.SpaceEntry{{Who: "bob", Role: people.SpaceOwns}}
			return wk.SpaceMembersOp(alice, "shed", bobs, spacesSpaceMembersYes(wk, "shed", bobs))
		},
		"ended": func(wk *spacesTestWiki) (err error) {
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				_, err = wk.EndSpaceOp(ph, alice, "shed", "", "", "", "", false)
				if ask, ok := errors.AsType[*shared.AskError](err); ok {
					_, err = wk.EndSpaceOp(ph, alice, "shed", "", "", "", ask.Digest(), false)
				}
			})
			return err
		},
	} {
		wk := shedWithLists(t)
		if err := makePrivateResumeStopAt(t, wk, 3); err == nil {
			t.Fatal("Make private again wasn't stopped")
		}
		if err := change(wk); err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		onceMadeReads(t, wk, when, "later", map[string]bool{"alice": true, "bob": false, "carol": false})
		onceMadeReads(t, wk, when, "nolist", map[string]bool{"bob": true, "carol": true})
	}
}

// Handed on to bob after alice's Make private stopped, and made private by
// him: the list left in alice's private space is still no one's to read
// but hers, though the ended file names bob alone and his space's
// repository.
func TestAStoppedMakePrivateMadePrivateByAnotherHidesTheListNames(t *testing.T) {
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	wk := shedWithLists(t)
	if err := makePrivateResumeStopAt(t, wk, 3); err == nil {
		t.Fatal("Make private again wasn't stopped")
	}
	bobs := []people.SpaceEntry{{Who: "bob", Role: people.SpaceOwns}}
	if err := wk.SpaceMembersOp(alice, "shed", bobs, spacesSpaceMembersYes(wk, "shed", bobs)); err != nil {
		t.Fatal(err)
	}
	if err := makePrivateNow(t, wk, bob, "shed"); err != nil {
		t.Fatal(err)
	}
	if sp := wk.ReadSpace("shed"); !sp.EndedPrivateOf("bob") {
		t.Fatalf("shed's file: %+v", sp)
	}
	onceMadeReads(t, wk, "bob's now", "later", map[string]bool{"alice": true, "bob": false, "carol": false})
	onceMadeReads(t, wk, "bob's now", "todo", map[string]bool{"alice": false, "bob": true, "carol": false})
	onceMadeReads(t, wk, "bob's now", "nolist", map[string]bool{"alice": true, "bob": true, "carol": true})
}
