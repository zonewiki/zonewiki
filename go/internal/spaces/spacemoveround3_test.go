package spaces

// What an open space's move is told by under its locks and in whose
// words: the intent as it is there, its mover a user of the settings, and
// an intent that can't be read said without the server's paths.

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// The finish writes the list its intent has under the settings lock, not
// the one read before it: a user another process removed in between is out
// of it, so the next user of the name sees nothing of the space.
func TestSpaceMoveFinishReadsItsIntentUnderTheLock(t *testing.T) {
	wk := spaceMoveLastWordShare(t)
	open, err := wk.OpenSpaceIntents()
	if err != nil || len(open) != 1 {
		t.Fatalf("intents: %+v, %v", open, err)
	}
	spaceMoveLastWordSet(t, wk, func(f *settingsfile.File) { f.RemoveUser("bob") })
	spaceMoveLastWordSet(t, wk, func(f *settingsfile.File) {
		f.Set("bob", "password", people.HashPassword("other"))
		f.Set("bob", "role", "editor")
	})
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.finishSpaceMove(ph, open[0]); err != nil {
			t.Errorf("not finished: %v", err)
		}
	})
	if wk.CanSee(spaceMoveHeldAsker(wk, "bob"), "garden/plan") {
		t.Error("another bob sees the space")
	}
	if got := SpaceEntriesText(wk.ReadSpace("garden").Entries); strings.Contains(got, "bob") || !strings.Contains(got, "alice:owns") {
		t.Errorf("its members: %q", got)
	}
}

// A mover taken out of the settings file by hand, which changes no list,
// is no user any more: their Share…, whose list still names them owning,
// moves nothing.
func TestSpaceMoveMoverTakenOutByHandStays(t *testing.T) {
	wk := spaceMoveLastWordShare(t)
	f, err := people.ReadConfigFile(wk.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	f.RemoveUser("alice")
	if err := os.WriteFile(wk.ConfigPath(), []byte(f.Text()), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.LastStat, wk.LastLook = nil, wk.LastLook.AddDate(-1, 0, 0)
	if err := wk.reloadSettings(); err != nil || wk.LatestSettings().Users["alice"] != nil {
		t.Fatalf("alice is still a user (%v)", err)
	}
	open, err := wk.OpenSpaceIntents()
	if err != nil || len(open) != 1 || !strings.Contains(string(open[0].File), "alice") {
		t.Fatalf("the intent: %+v, %v", open, err)
	}
	spaceMoveLastWordStays(t, wk, "alice, who asked for it, is no user")
}

// While an intent can't be read, Share…, Make private and Remove are
// refused in words for their user, naming no file of the server; the log
// says which.
func TestSpaceMoveUntoldSaysNoPath(t *testing.T) {
	wk := spaceMoveHeldWiki(t)
	spaceMoveHeldBroken(t, wk, store.SpaceIntent{ID: "broken"})
	alice := spaceMoveHeldAsker(wk, "alice")
	for name, op := range map[string]func(shared.PagesHeld) error{
		"Share…": func(ph shared.PagesHeld) error {
			_, err := wk.SharePrivateOp(ph, alice, "garden", "", "", nil, "")
			return err
		},
		"Make private": func(ph shared.PagesHeld) error { return wk.MakePrivateOp(ph, alice, "dev", "") },
		"Remove":       func(ph shared.PagesHeld) error { return wk.RemovePrivateSpaceOp(ph, alice, "garden", "") },
		"under the locks": func(ph shared.PagesHeld) error {
			return wk.moveSpaceStore(ph, alice, store.SpaceIntent{Old: "dev", New: "~/alice/dev", Direction: store.SpacePrivate},
				spaceMoveFile{Name: "dev"}, func(*store.SettingsLock) error { return nil })
		},
	} {
		var err error
		said := spacesStderrOf(t, func() { wk.WithPagesLocked(func(ph shared.PagesHeld) { err = op(ph) }) })
		if err == nil || !strings.HasPrefix(err.Error(), "Nothing was changed: ") || strings.Contains(err.Error(), "broken") {
			t.Errorf("%s: %v", name, err)
		}
		if !strings.Contains(said, "broken") {
			t.Errorf("%s: the log: %q", name, said)
		}
	}
}

// What keeps a user from being made while an intent can't be read never
// tells the host to remove it: it may be all that says where a space's
// pages are.
func TestSpaceMoveUnreadIsNotToBeRemoved(t *testing.T) {
	wk := spaceMoveHeldWiki(t)
	spaceMoveHeldBroken(t, wk, store.SpaceIntent{ID: "broken"})
	err := wk.ChangeSettings("", func(f *settingsfile.File) error {
		f.Set("carol", "password", people.HashPassword("pw"))
		return nil
	})
	if err == nil || strings.Contains(err.Error(), "or remove it") || !strings.Contains(err.Error(), "Don't remove") {
		t.Errorf("said: %v", err)
	}
}

// A user removed while a Share… naming them can't be read goes all the
// same, and once it can be read again the next user of the name is out of
// its list, whether they come before the start that finishes it or after.
func TestSpaceMoveUserRemovedWhileItsIntentIsUnread(t *testing.T) {
	for _, startFirst := range []bool{false, true} {
		wk := spaceMoveLastWordShare(t)
		open, err := wk.OpenSpaceIntents()
		if err != nil || len(open) != 1 {
			t.Fatalf("intents: %+v, %v", open, err)
		}
		at := wk.StatePath("sequences", open[0].ID, "intent.json")
		text, err := os.ReadFile(at)
		if err != nil {
			t.Fatal(err)
		}
		spaceMoveHeldBroken(t, wk, open[0])
		spaceMoveLastWordSet(t, wk, func(f *settingsfile.File) { f.RemoveUser("bob") })
		if wk.LatestSettings().Users["bob"] != nil {
			t.Fatal("bob is still a user")
		}
		if err := os.WriteFile(at, text, 0o600); err != nil {
			t.Fatal(err)
		}
		again := func() {
			spaceMoveLastWordSet(t, wk, func(f *settingsfile.File) {
				f.Set("bob", "password", people.HashPassword("other"))
				f.Set("bob", "role", "editor")
			})
		}
		if !startFirst {
			again()
		}
		wk.WithPagesLocked(wk.FinishSpaceMove)
		if startFirst {
			again()
		}
		if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 {
			t.Errorf("start first %v: not finished: %+v, %v", startFirst, open, err)
		}
		if wk.CanSee(spaceMoveHeldAsker(wk, "bob"), "garden/plan") {
			t.Errorf("start first %v: another bob sees the space", startFirst)
		}
	}
}
