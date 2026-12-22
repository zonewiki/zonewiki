package spaces

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
)

// placeOnDiskYes: op asked and said yes to; what it said and its error.
func placeOnDiskYes(wk *spacesTestWiki, op func(ph shared.PagesHeld, yes string) error) (said string, err error) {
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		err = op(ph, "")
		var ask *shared.AskError
		if errors.As(err, &ask) {
			said = ask.Text()
			err = op(ph, ask.Digest())
		}
	})
	return said, err
}

// In a store per space, a private space removed leaves its folder with
// its repository, which no store keeps then. Make private of an empty
// made space of its name is refused before its question, naming the
// folder to its user alone; the page and its history stay.
func TestMakePrivateOverARemovedPrivateSpaceIsRefused(t *testing.T) {
	wk := spaceMoveWiki(t)
	as := func(name string) access.Asker { u := access.AsUser(name); u.Under = wk.LatestSettings(); return u }
	page := filepath.Join(wk.Cfg.Data, "~", "alice", "notes", "n.md")
	kept := func(when, log string) string {
		t.Helper()
		text, err := os.ReadFile(page)
		got := spaceMoveGit(t, wk, "~/alice/notes", "log", "--format=%H", "--", "n.md")
		if err != nil || !strings.Contains(string(text), "# N\n") || got == "" || log != "" && got != log {
			t.Fatalf("%s: the page %q (%v), its history %q, was %q", when, text, err, got, log)
		}
		return got
	}
	makePrivate := func(who string) (string, error) {
		return placeOnDiskYes(wk, func(ph shared.PagesHeld, yes string) error { return wk.MakePrivateOp(ph, as(who), "notes", yes) })
	}
	log := kept("at first", "")
	if _, err := placeOnDiskYes(wk, func(ph shared.PagesHeld, yes string) error {
		return wk.RemovePrivateSpaceOp(ph, as("alice"), "notes", yes)
	}); err != nil {
		t.Fatal(err)
	}
	kept("removed", log)

	spacesWriteSpace(t, wk, "notes", "title = Notes\nmembers = alice:owns\n")
	if _, err := makePrivate("bob"); !errors.Is(err, refusal.ErrNotFound) {
		t.Errorf("bob, not in it: %v", err)
	}
	less := as("alice")
	less.NoPrivate = true
	if said, err := placeOnDiskYes(wk, func(ph shared.PagesHeld, yes string) error { return wk.MakePrivateOp(ph, less, "notes", yes) }); said != "" || err == nil || strings.Contains(err.Error(), "~/alice") {
		t.Errorf("a connection of alice's not given Private is told of her folder: %v", err)
	}
	if said, err := makePrivate("alice"); said != "" || !spacesRefusedWith(err, refusal.RefusedExists) ||
		!strings.Contains(err.Error(), makePrivateNoSpacesSaid("~/alice/notes")) {
		t.Fatalf("asked %q, refused %v; want refused for the folder, unasked", said, err)
	}
	kept("refused", log)
	if sp, _ := wk.Space("notes"); sp.Ended {
		t.Error("the made space ended")
	}
}

// Bob alone in a made space notes: alice's folder of a removed private
// space of the name is nothing to his Make private, which asks as ever
// and names no folder of hers.
func TestMakePrivateSaysNothingOfAnothersRemovedSpace(t *testing.T) {
	wk := spaceMoveWiki(t)
	alice := access.AsUser("alice")
	alice.Under = wk.LatestSettings()
	if _, err := placeOnDiskYes(wk, func(ph shared.PagesHeld, yes string) error {
		return wk.RemovePrivateSpaceOp(ph, alice, "notes", yes)
	}); err != nil {
		t.Fatal(err)
	}
	spacesWriteSpace(t, wk, "notes", "title = Notes\nmembers = bob:owns\n")
	bob := access.AsUser("bob")
	bob.Under = wk.LatestSettings()
	said, err := placeOnDiskYes(wk, func(ph shared.PagesHeld, yes string) error { return wk.MakePrivateOp(ph, bob, "notes", yes) })
	if err != nil || said == "" || strings.Contains(said, "alice") {
		t.Errorf("bob is asked %q, then %v", said, err)
	}
}

// Every caller of FolderUse and FolderLies refuses what lies at a store's
// place that no store keeps: a folder, an empty one, a file, a link, one
// spelled in another case.
func TestWhatLiesAtAStoresPlaceIsInTheWayForEveryCaller(t *testing.T) {
	spacesOnDiskOnly(t, "a folder, a file and a link past Zonewiki")
	plant := map[string]func(p string) error{
		"folder": func(p string) error {
			return errors.Join(os.Mkdir(p, 0o755), os.WriteFile(filepath.Join(p, "x.md"), []byte("# X\n"), 0o644))
		},
		"empty":      func(p string) error { return os.Mkdir(p, 0o755) },
		"file":       func(p string) error { return os.WriteFile(p, []byte("x"), 0o644) },
		"link":       func(p string) error { return os.Symlink(t.TempDir(), p) },
		"other case": func(p string) error { return os.Mkdir(filepath.Join(filepath.Dir(p), "Barn"), 0o755) },
	}
	for what, plant := range plant {
		t.Run(what, func(t *testing.T) {
			wk := adoptSpacedWiki(t)
			ph, alice := sharedtest.HoldPages(t, wk), access.AsUser("alice")
			spacesWriteSpace(t, wk, "barn", "title = Barn\nmembers = alice:owns\n")
			sp, p := privateChecksSpace(t, wk, "barn")
			for _, at := range []string{"~/alice/barn", "~/dana/home"} {
				if err := os.MkdirAll(filepath.Dir(filepath.Join(wk.Cfg.Data, at)), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := wk.folderInTheWay(alice, sp, p); err != nil || wk.userNameHasHistory("dana") {
				t.Fatalf("in the way before anything is there: %v, dana %v", err, wk.userNameHasHistory("dana"))
			}
			if err := plant(filepath.Join(wk.Cfg.Data, "~", "alice", "barn")); err != nil {
				t.Fatal(err)
			}
			if err := wk.folderInTheWay(alice, sp, p); !spacesRefusedWith(err, refusal.RefusedExists) {
				t.Errorf("folderInTheWay: %v", err)
			}
			if again, _, _, _ := wk.makePrivateAgain(alice, sp, p); again {
				t.Error("makePrivateAgain takes it for a stop's")
			}
			if err := wk.MakePrivateOp(ph, alice, "barn", ""); !spacesRefusedWith(err, refusal.RefusedExists) || strings.Contains(err.Error(), "you removed") {
				t.Errorf("Make private: %v", err)
			}
			if _, err := wk.moveFolderInto(ph, alice, "barn", "~/alice/barn", nil, nil, "Move", "Out", "Left", "moving"); err == nil {
				t.Error("moveFolderInto went ahead")
			}
			if what != "other case" {
				if err := plant(filepath.Join(wk.Cfg.Data, "~", "dana", "home")); err != nil {
					t.Fatal(err)
				}
				if !wk.userNameHasHistory("dana") {
					t.Error("dana's name is free to sign up with")
				}
			}
			if err := os.RemoveAll(filepath.Join(wk.Cfg.Data, people.SpaceFileName("barn"))); err != nil {
				t.Fatal(err)
			}
			wk.TakeSpacesNow()
			if err := os.RemoveAll(filepath.Join(wk.Cfg.Data, "barn")); err != nil {
				t.Fatal(err)
			}
			if err := plant(filepath.Join(wk.Cfg.Data, "barn")); err != nil {
				t.Fatal(err)
			}
			for _, existing := range []bool{false, true} {
				if _, err := wk.MakeSpaceOnHost("barn", entries(t, wk, "alice:owns"), existing); err == nil {
					t.Errorf("the host made barn (--existing-folder %v)", existing)
				}
			}
			if _, err := wk.MakeSpaceOp(alice, "barn", "", nil); !spacesRefusedWith(err, refusal.RefusedExists) {
				t.Errorf("made on the web: %v", err)
			}
		})
	}
}

// On SQLite, whose database keeps the pages, no disk is asked for a
// private space's name: a stray folder ~/alice/fresh doesn't refuse Only
// me of it.
func TestOnlyMeAsksNoDiskOnSQLite(t *testing.T) {
	if store.OpenerInUse() == nil {
		t.Skip("a wiki kept whole on a space's paths is SQLite's (-tags sqlitestore)")
	}
	wk := spacesSpacesWiki(t)
	if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "~", "alice", "fresh"), 0o755); err != nil {
		t.Fatal(err)
	}
	alice := access.AsUser("alice")
	if _, err := wk.MakePrivateSpaceOp(sharedtest.HoldPages(t, wk), alice, "fresh", ""); err != nil || !wk.ownPrivateSpace(alice, "fresh") {
		t.Errorf("Only me beside a stray folder on the disk: %v", err)
	}
}

// Where alice's folder can't be listed what lies at her space's place
// can't be told: Only me counts the name as taken, writes nothing, and
// the log alone says which folder and why.
func TestOnlyMeLogsAPlaceItCantList(t *testing.T) {
	spacesOnDiskOnly(t, "a folder whose mode keeps it from being listed")
	if !modetest.FolderModeHolds(t) {
		t.Skip("this process lists a folder past its mode")
	}
	wk := adoptSpacedWiki(t)
	dir := filepath.Join(wk.Cfg.Data, "~", "alice")
	if err := errors.Join(os.MkdirAll(dir, 0o755), os.Chmod(dir, 0o311)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	var err error
	log := spacesStderrOf(t, func() {
		_, err = wk.MakePrivateSpaceOp(sharedtest.HoldPages(t, wk), access.AsUser("alice"), "fresh", "")
	})
	if !spacesRefusedWith(err, refusal.RefusedExists) || strings.Contains(err.Error(), "~/alice") || strings.Contains(err.Error(), dir) {
		t.Errorf("refused with %v; want the name taken, no folder named", err)
	}
	if !strings.Contains(log, "~/alice/fresh") || !strings.Contains(log, dir+": permission denied") {
		t.Errorf("the log doesn't say which folder and why: %q", log)
	}
	if _, err := os.Lstat(wk.StatePath(people.SpaceFilesDir, "~alice", "fresh")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the space's file is there (%v)", err)
	}
}
