package spaces

// A space's operation an earlier run left open (its intent in
// .zone/sequences/): kept, said at the start, and what it names held, on
// git and on SQLite.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// openIntentWiki: a wiki with alice's private space garden and an open
// intent of a deletion of it, whose id is returned.
func openIntentWiki(t *testing.T) (*spacesTestWiki, string) {
	t.Helper()
	wk := shedWiki(t)
	spacesWriteSpace(t, wk, "~alice/garden", "title = Garden\n")
	si, err := wk.WriteSpaceIntent(store.SpaceIntent{User: "alice", Key: "~/alice/garden", Direction: store.SpaceErase, Erase: &store.SpaceErased{Owner: "alice"}})
	if err != nil {
		t.Fatal(err)
	}
	return wk, si.ID
}

// openIntentUnread: the intent id no longer one that can be read.
func openIntentUnread(t *testing.T, wk *spacesTestWiki, id string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(wk.StatePath("sequences"), id, "intent.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// openIntentUsers: the settings changed by the host.
func openIntentUsers(wk *spacesTestWiki, edit func(f *settingsfile.File)) error {
	return wk.ChangeSettings("", func(f *settingsfile.File) error { edit(f); return nil })
}

// A start finishes no open intent: it says each in the log by its id and
// its space, and keeps it; so does the next. One that can't be read is
// said and kept too.
func TestAnOpenIntentIsSaidAtTheStartAndKept(t *testing.T) {
	wk, id := openIntentWiki(t)
	for range 2 {
		said := spacesStderrOf(t, func() { wk.WithPagesLocked(wk.FinishSpaceMove) })
		if strings.Count(said, id) != 1 || !strings.Contains(said, "~/alice/garden") {
			t.Errorf("the log: %q", said)
		}
		if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 1 || open[0].Stage != store.SpaceStageStart {
			t.Fatalf("not kept: %+v, %v", open, err)
		}
	}
	openIntentUnread(t, wk, id)
	said := spacesStderrOf(t, func() { wk.WithPagesLocked(wk.FinishSpaceMove) })
	if strings.Count(said, id) != 1 || !strings.Contains(said, "can't be read: kept") {
		t.Errorf("one that can't be read, the log: %q", said)
	}
	if kept, err := os.ReadFile(filepath.Join(wk.StatePath("sequences"), id, "intent.json")); err != nil || string(kept) != "{" {
		t.Errorf("one that can't be read isn't kept: %q, %v", kept, err)
	}
}

// The space an open intent names is neither closed nor made anew
// (unfinishedRefused, keyHeld).
func TestAnOpenIntentHoldsItsSpace(t *testing.T) {
	wk, _ := openIntentWiki(t)
	alice := access.AsUser("alice")
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.EndSpaceOp(ph, alice, "~alice/garden", ""); !spacesRefusedWith(err, refusal.RefusedConflict) || !strings.Contains(err.Error(), "touches it is left unfinished") {
			t.Errorf("Close: %v", err)
		}
	})
	if there, err := wk.SpaceFileThere("~alice/garden"); !there || err != nil {
		t.Errorf("the private file: %v, %v", there, err)
	}
	privateFileGone(t, wk, "garden")
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.MakePrivateSpaceOp(ph, alice, "garden", ""); !spacesRefusedWith(err, refusal.RefusedExists) {
			t.Errorf("made anew: %v", err)
		}
	})
}

// The name of a made space an open deletion names stays taken once nothing
// else of the space is there, no file and no folder (keyHeld).
func TestAnOpenIntentHoldsAMadeSpacesName(t *testing.T) {
	wk := shedWiki(t)
	if wk.SpaceNameTaken("cellar") {
		t.Fatal("cellar is taken before anything names it")
	}
	if _, err := wk.WriteSpaceIntent(store.SpaceIntent{User: "alice", Key: "cellar", Direction: store.SpaceErase, Erase: &store.SpaceErased{}}); err != nil {
		t.Fatal(err)
	}
	if !wk.SpaceNameTaken("cellar") {
		t.Error("its name is free")
	}
	if _, err := wk.MakeSpaceOp(access.AsUser("alice"), "cellar", "", nil); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("made anew: %v", err)
	}
}

// While an intent can't be read, Close is refused in words for its user,
// naming no file of the server; the log says which.
func TestAnUnreadIntentIsSaidWithoutItsPath(t *testing.T) {
	wk, id := openIntentWiki(t)
	openIntentUnread(t, wk, id)
	var err error
	said := spacesStderrOf(t, func() {
		wk.WithPagesLocked(func(ph shared.PagesHeld) { err = wk.EndSpaceOp(ph, access.AsUser("alice"), "~alice/garden", "") })
	})
	if !spacesRefusedWith(err, refusal.RefusedConflict) || !strings.Contains(err.Error(), "the record of an unfinished change can't be read") || strings.Contains(err.Error(), id) {
		t.Errorf("Close: %v", err)
	}
	if !strings.Contains(said, id) {
		t.Errorf("the log: %q", said)
	}
}

// While an intent can't be read no user is made, as whom it names can't be
// told, and the host isn't told to remove it; a user is removed all the
// same.
func TestAnUnreadIntentLetsNoUserCome(t *testing.T) {
	wk, id := openIntentWiki(t)
	zoe := func(f *settingsfile.File) { f.Set("zoe", "password", people.HashPassword("pw")) }
	if err := openIntentUsers(wk, func(f *settingsfile.File) {
		for _, name := range []string{"alice", "bob"} { // in the file, not only in the settings
			f.Set(name, "password", people.HashPassword("pw"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	openIntentUnread(t, wk, id)
	err := openIntentUsers(wk, zoe)
	if err == nil || wk.LatestSettings().Users["zoe"] != nil {
		t.Fatalf("zoe was made: %v", err)
	}
	if strings.Contains(err.Error(), "or remove it") || !strings.Contains(err.Error(), "Don't remove") {
		t.Errorf("said: %v", err)
	}
	if err := openIntentUsers(wk, func(f *settingsfile.File) { f.RemoveUser("bob") }); err != nil || wk.LatestSettings().Users["bob"] != nil {
		t.Errorf("bob isn't removed: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(wk.StatePath("sequences"), id)); err != nil {
		t.Fatal(err)
	}
	if err := openIntentUsers(wk, zoe); err != nil {
		t.Errorf("zoe once nothing is open: %v", err)
	}
}
