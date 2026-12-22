package spaces

import (
	"errors"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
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
	spacesOnDiskOnly(t, "not yet on this store: "+"Make private leaves the space's files at the old name there (rps-6e-sqlmove-flip)")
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
// once an alice is added again.
func TestARemovedUsersOnceMadeListNamesStayHidden(t *testing.T) {
	wk := spaceMoveWiki(t)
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

// While Make private stands between its rename and its files, no message
// with "#" is read, and once a start finished it the names are alice's.
func TestAStoppedMakePrivateHidesTheListNames(t *testing.T) {
	wk := onceMadeWiki(t)
	err, start := makePrivateFileStopped(t, wk)
	if err == nil {
		t.Fatal("not stopped")
	}
	onceMadeReads(t, wk, "stopped", "attic", map[string]bool{"alice": false, "bob": false})
	start()
	onceMadeReads(t, wk, "finished", "attic", map[string]bool{"alice": true, "bob": false})
}

// Share…'s take-back stopped at its files hides the names from all; done,
// they are the new members'.
func TestAStoppedTakeBackHidesTheListNames(t *testing.T) {
	wk := onceMadeWiki(t)
	if err := makePrivateNow(t, wk, access.AsUser("alice"), "shed"); err != nil {
		t.Fatal(err)
	}
	stop := errors.New("stopped")
	spaceMoving = func(stage string) error {
		if stage == store.SpaceStageFiles {
			return stop
		}
		return nil
	}
	err := spaceMoveShare(t, wk, "shed")
	spaceMoving = nil
	if err == nil {
		t.Fatal("not stopped")
	}
	onceMadeReads(t, wk, "stopped", "attic", map[string]bool{"alice": false, "bob": false})
	wk.WithPagesLocked(wk.FinishSpaceMove)
	onceMadeReads(t, wk, "finished", "attic", map[string]bool{"alice": true, "bob": false})
}
