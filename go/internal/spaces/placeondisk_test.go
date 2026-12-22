package spaces

import (
	"errors"
	"fmt"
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
			if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "~", "alice"), 0o755); err != nil {
				t.Fatal(err)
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
				home := filepath.Join(wk.Cfg.Data, "~", "dana", "home")
				if err := errors.Join(os.Mkdir(filepath.Dir(home), 0o755), plant(home)); err != nil {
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

// placeLeftPlants: what a test puts at barn's place on the disk while the
// server runs, which no store keeps; Barn, in another case, is none of
// barn's.
func placeLeftPlants(t *testing.T, wk *spacesTestWiki, what string) (at string) {
	t.Helper()
	at = filepath.Join(wk.Cfg.Data, "barn")
	var err error
	switch what {
	case "folder":
		err = errors.Join(os.Mkdir(at, 0o755), os.WriteFile(filepath.Join(at, "x.md"), []byte("# X\n"), 0o644))
	case "empty":
		err = os.Mkdir(at, 0o755)
	case "file":
		err = os.WriteFile(at, []byte("x"), 0o644)
	case "other case":
		at = filepath.Join(wk.Cfg.Data, "Barn")
		err = os.Mkdir(at, 0o755)
	}
	if err != nil {
		t.Fatal(err)
	}
	return at
}

// placeLeftWiki: alice's barn, made and never written to; on git with
// alice's private space barn beside, as a Make private that stopped leaves
// the two, and where started with its stores read as a start reads them.
func placeLeftWiki(t *testing.T, started bool) *spacesTestWiki {
	t.Helper()
	if store.OpenerInUse() != nil {
		wk := spacesOpsWiki(t)
		spaceFileAlone(t, wk, "barn", "title = Barn\nmembers = alice:owns\n")
		return wk
	}
	wk := adoptSpacedWiki(t)
	spacesWriteSpace(t, wk, "~alice/barn", "title = Barn\n")
	if started {
		if err := wk.TakeFolder(wk.Cfg); err != nil {
			t.Fatal(err)
		}
		if _, err := wk.StartStores(wk.Settings()); err != nil {
			t.Fatal(err)
		}
		wk.PageStore()
	}
	spaceFileAlone(t, wk, "barn", "title = Barn\nmembers = alice:owns\n")
	return wk
}

// The end of a space made and never written to, at whose place something
// lies that no store keeps, is refused before its question in the
// removal's words, never asked as "It holds nothing"; what lies in another
// case alone, or on SQLite, whose spaces have no folder on the disk,
// doesn't stop it.
func TestAnEndIsRefusedOverWhatNoStoreKeeps(t *testing.T) {
	for _, what := range []string{"folder", "empty", "file", "other case"} {
		for _, started := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, started %v", what, started), func(t *testing.T) {
				wk := placeLeftWiki(t, started)
				at := placeLeftPlants(t, wk, what)
				_, err := os.Lstat(filepath.Join(wk.Cfg.Data, "barn"))
				refused := err == nil && store.OpenerInUse() == nil // a disk that ignores case: Barn is barn
				placeLeftEnd(t, wk, refused)
				if _, err := os.Lstat(at); err != nil {
					t.Errorf("what lay there is gone: %v", err)
				}
			})
		}
	}
}

// placeLeftEnd: alice ends barn: refused with nothing asked, whatever she
// says of its pages, or asked and ended.
func placeLeftEnd(t *testing.T, wk *spacesTestWiki, refused bool) {
	t.Helper()
	for _, pages := range []string{"", SpacePagesDelete} {
		said, err := placeOnDiskYes(wk, func(ph shared.PagesHeld, yes string) error {
			_, err := wk.EndSpaceOp(ph, access.AsUser("alice"), "barn", pages, "", "", yes, false)
			return err
		})
		if !refused {
			if said == "" || err != nil {
				t.Errorf("asked %q, then %v; want it ended", said, err)
			}
			break
		}
		if said != "" || err == nil || !strings.HasPrefix(err.Error(), "Nothing was deleted: what is in barn couldn't all be read") {
			t.Errorf("pages %q: asked %q, then %v; want it refused as unread", pages, said, err)
		}
	}
	if sp, _ := wk.Space("barn"); sp.Ended == refused {
		t.Errorf("ended: %v", sp.Ended)
	}
}

// Make private again of a space whose own folder is gone, its pages in
// Private, ends it though a stray Barn/ lies beside; what lies at exactly
// barn stops it.
func TestMakePrivateAgainEndsBesideAFolderInAnotherCase(t *testing.T) {
	spacesOnDiskOnly(t, "a folder past Zonewiki")
	for _, what := range []string{"other case", "empty"} {
		t.Run(what, func(t *testing.T) {
			wk := placeLeftWiki(t, true)
			placeLeftPlants(t, wk, what)
			_, err := os.Lstat(filepath.Join(wk.Cfg.Data, "barn"))
			stops := err == nil
			alice := access.AsUser("alice")
			alice.Under = wk.LatestSettings()
			_, err = placeOnDiskYes(wk, func(ph shared.PagesHeld, yes string) error { return wk.MakePrivateOp(ph, alice, "barn", yes) })
			if sp, _ := wk.Space("barn"); (err != nil) != stops || sp.Ended == stops {
				t.Errorf("%v, ended %v; want it stopped: %v", err, sp.Ended, stops)
			}
		})
	}
}
