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
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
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
			alice := access.AsUser("alice")
			spacesWriteSpace(t, wk, "barn", "title = Barn\nmembers = alice:owns\n")
			if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "~", "alice"), 0o755); err != nil {
				t.Fatal(err)
			}
			if held, _, err := wk.FolderUse("~/alice/barn"); held || err != nil || wk.userNameHasHistory("dana") {
				t.Fatalf("in the way before anything is there: %v, %v, dana %v", held, err, wk.userNameHasHistory("dana"))
			}
			if err := plant(filepath.Join(wk.Cfg.Data, "~", "alice", "barn")); err != nil {
				t.Fatal(err)
			}
			if held, notFolder, err := wk.FolderUse("~/alice/barn"); !held && !notFolder && err == nil && what != "other case" {
				t.Error("FolderUse: nothing there")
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
	if !storetest.KeptWhole() {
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
	log := plaintest.StderrOf(t, func() {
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
// alice's private space barn beside, and where started with its stores read as a start reads them.
func placeLeftWiki(t *testing.T, started bool) *spacesTestWiki {
	t.Helper()
	if storetest.KeptWhole() {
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
		storetest.StartStores(t, wk.Store, wk.Settings())
		wk.PageStore()
	}
	spaceFileAlone(t, wk, "barn", "title = Barn\nmembers = alice:owns\n")
	return wk
}

// The end of a space made and never written to, at whose place something
// lies that no store keeps, is refused before its question, in words
// that speak of no deletion, never asked as "It holds nothing"; what lies in another
// case alone, or on SQLite, whose spaces have no folder on the disk,
// doesn't stop it.
func TestAnEndIsRefusedOverWhatNoStoreKeeps(t *testing.T) {
	for _, what := range []string{"folder", "empty", "file", "other case"} {
		for _, started := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, started %v", what, started), func(t *testing.T) {
				wk := placeLeftWiki(t, started)
				at := placeLeftPlants(t, wk, what)
				_, err := os.Lstat(filepath.Join(wk.Cfg.Data, "barn"))
				refused := err == nil && !storetest.KeptWhole() // a disk that ignores case: Barn is barn
				placeLeftEnd(t, wk, refused)
				if _, err := os.Lstat(at); err != nil {
					t.Errorf("what lay there is gone: %v", err)
				}
			})
		}
	}
}

// placeLeftEnd: alice ends barn: refused with nothing asked, or asked and
// ended.
func placeLeftEnd(t *testing.T, wk *spacesTestWiki, refused bool) {
	t.Helper()
	said, err := placeOnDiskYes(wk, func(ph shared.PagesHeld, yes string) error {
		return wk.EndSpaceOp(ph, access.AsUser("alice"), "barn", yes)
	})
	switch {
	case !refused && (said == "" || err != nil):
		t.Errorf("asked %q, then %v; want it ended", said, err)
	case refused && (said != "" || err == nil || !strings.HasPrefix(err.Error(), "The space isn't closed: what is in barn couldn't all be read")):
		t.Errorf("asked %q, then %v; want it refused as unread", said, err)
	}
	if sp, _ := wk.Space("barn"); sp.Ended == refused {
		t.Errorf("ended: %v", sp.Ended)
	}
}
