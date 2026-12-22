package spaces

// The name an open space's move goes to is no one else's meanwhile, on
// git and on SQLite: every way a space's file comes about refuses it, and
// a start never moves a space into one that is someone else's.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// spaceMoveHeldWiki: spaceMoveWiki, or on SQLite spaceMoveSQLiteWiki,
// with bob's private spaces garden and dev, which hold nothing.
func spaceMoveHeldWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wiki := spaceMoveWiki
	if store.OpenerInUse() != nil {
		wiki = spaceMoveSQLiteWiki
	}
	wk := wiki(t)
	spacesWriteSpace(t, wk, "~bob/garden", "title = Bobs\n")
	wk.TakeSpacesNow()
	return wk
}

// spaceMoveHeldIntent: an open move left before anything of it moved, as
// Share… of alice's garden, or Make private of dev, writes it.
func spaceMoveHeldIntent(t *testing.T, wk *spacesTestWiki, direction string) store.SpaceIntent {
	t.Helper()
	f := spaceMoveFile{Name: "garden", Title: "Garden", Entries: []people.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}}, PrivateTitle: "Garden", Lists: []string{"todo"}}
	si := store.SpaceIntent{User: "alice", Old: "~/alice/garden", New: "garden", Direction: direction}
	if direction == store.SpacePrivate {
		f, si.Old, si.New = spaceMoveFile{Name: "dev", Title: "Dev"}, "dev", "~/alice/dev"
	}
	var err error
	if si.File, err = json.Marshal(f); err == nil {
		si, err = wk.WriteSpaceIntent(si)
	}
	if err != nil {
		t.Fatal(err)
	}
	return si
}

// spaceMoveHeldAt: what the key holds as the store tells it.
func spaceMoveHeldAt(t *testing.T, wk *spacesTestWiki, key storage.StoreKey) bool {
	t.Helper()
	there, err := wk.SpaceHeld(key)
	if err != nil {
		t.Fatal(err)
	}
	return there
}

// spaceMoveHeldAsker: user under the settings in effect.
func spaceMoveHeldAsker(wk *spacesTestWiki, user string) access.Asker {
	a := access.AsUser(user)
	a.Under = wk.LatestSettings()
	return a
}

// While Share… of alice's garden is open, the name is taken for bob's
// Make a space, Share… of his own garden (with nothing in it), the host's
// space add, with its folder too, and space adopt; alice's own Share… again
// is told that the space is being moved. Then the start finishes it, and
// bob sees none of it. An intent that can't be read takes every name.
func TestSpaceMoveNameHeldWhileShared(t *testing.T) {
	wk := spaceMoveHeldWiki(t)
	si := spaceMoveHeldIntent(t, wk, store.SpaceShare)
	bob := spaceMoveHeldAsker(wk, "bob")
	owner := []people.SpaceEntry{{Who: "bob", Role: people.SpaceOwns}}
	if _, err := wk.MakeSpaceOp(bob, "garden", "Bobs", nil); err == nil || !strings.Contains(err.Error(), "is taken") {
		t.Errorf("bob's Make a space: %v", err)
	}
	if err := wk.writeNewSpace("bob", "garden", "Bobs", owner); err == nil || !strings.Contains(err.Error(), "is taken") {
		t.Errorf("the file under its lock: %v", err)
	}
	if _, err := wk.MakeSpaceOnHost("garden", owner, false); err == nil {
		t.Error("space add made it")
	}
	if err := wk.nameFreeButFolder("garden"); !errors.Is(err, storage.ErrSpaceMoving) {
		t.Errorf("but for its folder: %v, want the move", err)
	}
	if got := wk.AdoptSpaceChecks("garden", "", owner, AdoptFirst); len(got) != 1 || got[0].Word != "taken" {
		t.Errorf("space adopt: %+v", got)
	}
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.SharePrivateOp(ph, bob, "garden", "", "", nil, ""); err == nil || !strings.Contains(err.Error(), "is taken") {
			t.Errorf("bob's Share… of his garden: %v", err)
		}
		// Past the name's check, as one that ran before alice's intent.
		err := wk.moveSpaceStore(ph, bob, store.SpaceIntent{Old: "~/bob/garden", New: "garden", Direction: store.SpaceShare},
			spaceMoveFile{Name: "garden", Entries: owner}, func(*store.SettingsLock) error { return nil })
		if !errors.Is(err, storage.ErrSpaceMoving) {
			t.Errorf("bob's Share… under the locks: %v, want the move", err)
		}
		if _, err := wk.SharePrivateOp(ph, spaceMoveHeldAsker(wk, "alice"), "garden", "", "", nil, ""); !errors.Is(err, storage.ErrSpaceMoving) {
			t.Errorf("alice's Share… again: %v, want the move", err)
		}
	})
	if there, err := wk.SpaceFileThere("garden"); there || err != nil {
		t.Fatalf("garden has a file: %v, %v", there, err)
	}
	wk.WithPagesLocked(wk.FinishSpaceMove)
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 {
		t.Errorf("not finished: %+v, %v", open, err)
	}
	if wk.CanSee(spaceMoveHeldAsker(wk, "bob"), "garden/plan") || !wk.CanSee(spaceMoveHeldAsker(wk, "alice"), "garden/plan") {
		t.Error("bob sees the space, or alice doesn't")
	}
	if wk.SpaceNameTaken("barn") {
		t.Error("barn is taken")
	}
	spaceMoveHeldBroken(t, wk, si)
	if !wk.SpaceNameTaken("barn") {
		t.Error("barn is free while an intent can't be read")
	}
}

// spaceMoveHeldBroken: si's folder back, its intent.json no JSON.
func spaceMoveHeldBroken(t *testing.T, wk *spacesTestWiki, si store.SpaceIntent) {
	t.Helper()
	err := os.MkdirAll(wk.StatePath("sequences", si.ID), 0o700)
	if err == nil {
		err = os.WriteFile(wk.StatePath("sequences", si.ID, "intent.json"), []byte("{"), 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// While Make private of dev is open, before its pages moved and after
// (its files not written), alice's Only me of dev, space adopt of her
// ~/alice/dev and Make private again leave it to the start, which
// finishes it.
func TestSpaceMoveNameHeldWhileMadePrivate(t *testing.T) {
	for _, moved := range []bool{false, true} {
		wk := spaceMoveHeldWiki(t)
		si := spaceMoveHeldIntent(t, wk, store.SpacePrivate)
		if moved {
			if err := wk.RenameSpaceStore(si.ID); err != nil {
				t.Fatal(err)
			}
		}
		alice := spaceMoveHeldAsker(wk, "alice")
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			if _, err := wk.MakePrivateSpaceOp(ph, alice, "dev", ""); err == nil {
				t.Errorf("moved %v: Only me made it", moved)
			}
			if err := wk.MakePrivateOp(ph, alice, "dev", ""); !errors.Is(err, storage.ErrSpaceMoving) {
				t.Errorf("moved %v: Make private again: %v, want the move", moved, err)
			}
		})
		if got := wk.AdoptSpaceChecks("~/alice/dev", "", nil, AdoptFirst); len(got) == 0 || got[0].Word != "taken" {
			t.Errorf("moved %v: space adopt: %+v", moved, got)
		}
		if there, err := wk.SpaceFileThere("~alice/dev"); there || err != nil {
			t.Fatalf("moved %v: ~alice/dev has a file: %v, %v", moved, there, err)
		}
		wk.WithPagesLocked(wk.FinishSpaceMove)
		if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 {
			t.Errorf("moved %v: not finished: %+v, %v", moved, open, err)
		}
		if !wk.CanSee(spaceMoveHeldAsker(wk, "alice"), "~/alice/dev/plan") {
			t.Errorf("moved %v: alice doesn't see her page", moved)
		}
	}
}

// A space file written by hand while a move is open, that makes the
// space someone else's or can't be read, stops every start before
// anything moves; the log says what an admin can do, and once the file is
// right the next start finishes the move.
func TestSpaceMoveIntoSomeoneElsesSpaceNeverMoves(t *testing.T) {
	for name, tc := range map[string]struct{ direction, file, text, right string }{
		"share, bob's space":          {store.SpaceShare, "garden", "title = Bobs\nmembers = bob:owns\n", ""},
		"share, broken":               {store.SpaceShare, "garden", "nonsense\n", ""},
		"share, bob's, ended private": {store.SpaceShare, "garden", "members = bob:owns\nended = private\n", ""},
		"private, bob added":          {store.SpacePrivate, "dev", "title = Dev\nmembers = alice:owns, bob\n", "title = Dev\nmembers = alice:owns\n"},
		"private, bob's now":          {store.SpacePrivate, "dev", "title = Dev\nmembers = bob:owns\n", "title = Dev\nmembers = alice:owns\n"},
		"private, hers broken":        {store.SpacePrivate, "~alice/dev", "nonsense\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			wk := spaceMoveHeldWiki(t)
			si := spaceMoveHeldIntent(t, wk, tc.direction)
			spaceMoveGuardFile(t, wk, tc.file, tc.text)
			wk.TakeSpacesNow()
			for range 2 {
				said := spacesStderrOf(t, func() { wk.WithPagesLocked(wk.FinishSpaceMove) })
				if !strings.Contains(said, "An admin can") || !strings.Contains(said, "sequences/"+si.ID) {
					t.Errorf("the log: %q", said)
				}
				if !spaceMoveHeldAt(t, wk, si.Old) || spaceMoveHeldAt(t, wk, si.New) {
					t.Fatal("the space was moved")
				}
			}
			if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 1 || open[0].Stage != store.SpaceStageStart {
				t.Errorf("the intent: %+v, %v; want it kept at its start", open, err)
			}
			if got, _, err := wk.ReadSpaceFile(tc.file); err != nil || got != tc.text {
				t.Errorf("the file: %q, %v", got, err)
			}
			if tc.right == "" {
				if err := os.Remove(wk.StatePath(people.SpaceFilesDir, tc.file)); err != nil {
					t.Fatal(err)
				}
			} else {
				spaceMoveGuardFile(t, wk, tc.file, tc.right)
			}
			wk.TakeSpacesNow()
			wk.WithPagesLocked(wk.FinishSpaceMove)
			if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 || !spaceMoveHeldAt(t, wk, si.New) {
				t.Errorf("not finished once the file is right: %+v, %v", open, err)
			}
		})
	}
}

// spaceMoveHeldUnlisted: the pages' store, which can't list what lies
// under *bad ("": it can); every other call is the store's own.
type spaceMoveHeldUnlisted struct {
	storage.Store
	bad *string
}

type spaceMoveHeldUnlistedFiles struct {
	storage.Files
	bad *string
}

func (s spaceMoveHeldUnlisted) Files() storage.Files {
	return spaceMoveHeldUnlistedFiles{s.Store.Files(), s.bad}
}

func (f spaceMoveHeldUnlistedFiles) Entries(ctx context.Context, in storage.Scope, each func(storage.Entry) bool) error {
	if *f.bad != "" && reflect.DeepEqual(in, storage.Under(*f.bad)) {
		return errors.New("not listed")
	}
	return f.Files.Entries(ctx, in, each)
}

// spaceMoveHeldBreaks: on wk what a key holds can't be told once the
// function returned is called with it, for the rest of the test: a listing
// that fails on SQLite; on git a file where a folder of its path was (the
// key's own for a made space).
func spaceMoveHeldBreaks(t *testing.T, wk *spacesTestWiki) func(key string) {
	t.Helper()
	was := store.OpenerInUse()
	if was == nil {
		return func(key string) {
			t.Helper()
			at := filepath.Join(wk.Cfg.Data, filepath.FromSlash(key))
			if strings.Contains(key, "/") {
				at = filepath.Dir(at) // ~/alice
			}
			// Kept beside it, so that nothing is lost.
			if err := errors.Join(os.Rename(at, at+"-kept"), os.WriteFile(at, []byte("no folder\n"), 0o600)); err != nil {
				t.Fatal(err)
			}
		}
	}
	bad := new(string)
	wk.ClosePages()
	store.UseStore(&store.Opener{Caps: was.Caps, Open: func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
		s, err := was.Open(db, rules, sync)
		return spaceMoveHeldUnlisted{s, bad}, err
	}})
	t.Cleanup(func() { store.UseStore(was) })
	wk.PageStore()
	return func(key string) { *bad = key }
}

// spaceMoveHeldMove: Make private of dev, past its question, recheck
// asked under the locks.
func spaceMoveHeldMove(wk *spacesTestWiki, recheck func()) (err error) {
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		err = wk.moveSpaceStore(ph, access.AsUser("alice"), store.SpaceIntent{Old: "dev", New: "~/alice/dev", Direction: store.SpacePrivate},
			spaceMoveFile{Name: "dev", Title: "Dev"}, func(*store.SettingsLock) error { recheck(); return nil })
	})
	return err
}

// Where it can't be told what the old key or the new one holds, that is
// never read as nothing: the move is refused with no intent and no file
// written, so no page is left at a place that is no one's.
func TestSpaceMoveWhatAKeyHoldsUntoldIsRefused(t *testing.T) {
	for _, key := range []string{"dev", "~/alice/dev"} {
		t.Run(key, func(t *testing.T) {
			wk := spaceMoveHeldWiki(t)
			breaks := spaceMoveHeldBreaks(t, wk)
			recheck := func() { breaks(key) } // after the new key's look, before the old one's
			if key != "dev" {
				breaks(key)
				recheck = func() {}
			}
			if err := spaceMoveHeldMove(wk, recheck); err == nil {
				t.Error("the move went ahead")
			}
			if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 {
				t.Errorf("intents: %+v, %v", open, err)
			}
			if there, err := wk.SpaceFileThere("~alice/dev"); there || err != nil {
				t.Errorf("the private file: %v, %v", there, err)
			}
			if text, _, err := wk.ReadSpaceFile("dev"); err != nil || strings.Contains(text, people.EndedPrivate) {
				t.Errorf("dev's file: %q, %v", text, err)
			}
		})
	}
}

// Something at the new key refuses the move under its locks in its
// operation's words, a file there too, which is no folder (git): Make
// private names the place in the way, Share… says the name is taken.
func TestSpaceMoveNewKeyInTheWaySaid(t *testing.T) {
	for _, file := range []bool{false, true} {
		if file && store.OpenerInUse() != nil {
			continue // no file but an entry there
		}
		wk := spaceMoveHeldWiki(t)
		for _, key := range []string{"~/alice/dev", "garden"} {
			at := filepath.Join(wk.Cfg.Data, filepath.FromSlash(key))
			switch {
			case store.OpenerInUse() != nil:
				if err := spaceMoveSQLitePut(t, wk, "alice", key+"/p.md", "# P\n"); err != nil {
					t.Fatal(err)
				}
			case file:
				if err := os.WriteFile(at, []byte("x"), 0o600); err != nil {
					t.Fatal(err)
				}
			default:
				if err := os.MkdirAll(at, 0o700); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := spaceMoveHeldMove(wk, func() {}); err == nil || err.Error() != msgMakePrivateFolderThere.With("~/alice/dev").String() {
			t.Errorf("file %v: Make private: %v", file, err)
		}
		err := wk.spaceMoveFolderFree(store.SpaceIntent{Old: "~/alice/garden", New: "garden", Direction: store.SpaceShare})
		if err == nil || err.Error() != msgSpaceNameTaken.With("garden").String() {
			t.Errorf("file %v: Share…: %v", file, err)
		}
	}
}
