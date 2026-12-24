package spaces

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/store/storetest"
)

// A name a watch names is taken (watchesName): the test below holds that
// a watch file that can't be read takes it too, not that none ever does.
func TestASpacesNameIsTakenByAWatchOfItsFolder(t *testing.T) {
	wk := testSpaces(t, nil)
	if wk.SpaceNameTaken("garden") {
		t.Fatal("taken before anything names it")
	}
	nameTakenWrite(t, wk.WatchPath("bob"), `{"watch":{"Garden/plan":1}}`)
	if !wk.SpaceNameTaken("garden") {
		t.Error("a watch of a page in its folder: the name isn't taken")
	}
}

// nameTakenFolder: what besides its folder takes the name of a space made
// on it, nil for nothing (nameFreeButFolder, which space adopt asks too).
// FolderFreeToTake must say the same where one store keeps the wiki
// (SQLite), and never "free" where git keeps a repository per space, as no
// store says what the folder holds (spaceFolderHolds).
func nameTakenFolder(t *testing.T, wk *spacesTestWiki, name string) error {
	t.Helper()
	err := wk.nameFreeButFolder(name)
	if free, want := wk.FolderFreeToTake(name), err == nil && storetest.KeptWhole(); free != want {
		t.Errorf("%s's folder free to take: %v, want %v (%v)", name, free, want, err)
	}
	return err
}

// nameTakenGarden: the folder garden with a page and no space's file: in
// the store where it keeps the wiki whole, else on the disk alone, as a
// repository on .zone/repos takes the name (keyHeld).
func nameTakenGarden(t *testing.T, wk *spacesTestWiki) {
	t.Helper()
	if storetest.KeptWhole() {
		spacesPutFile(t, wk, layouttest.Space("garden", "plan.md"), []byte("# Plan\n"))
		return
	}
	adoptPut(t, wk, "garden/plan.md", "# Plan\n")
}

// What SpaceNameTaken can't read takes the name, so a new space never
// gets an old one's connection limits or watches past a read that failed
// (grantsName, watchesName): a grants file that can't be read, a watch
// file that can't be read, and the watch folder that can't be listed
// (where modes hold); a space made on its folder is refused alike
// (nameTakenFolder).
func TestASpacesNameIsTakenWhereWhatNamesItCantBeRead(t *testing.T) {
	plant := map[string]func(t *testing.T, wk *spacesTestWiki){
		"grants file": func(t *testing.T, wk *spacesTestWiki) {
			nameTakenWrite(t, wk.GrantsPath(), "{not json")
		},
		"watch file": func(t *testing.T, wk *spacesTestWiki) {
			nameTakenWrite(t, wk.WatchPath("bob"), "{not json")
		},
		"watch folder": func(t *testing.T, wk *spacesTestWiki) {
			if !modetest.FolderModeHolds(t) {
				t.Skip("this process lists a folder past its mode")
			}
			nameTakenWrite(t, wk.WatchPath("bob"), "{}")
			nameTakenLock(t, filepath.Dir(wk.WatchPath("bob")))
		},
	}
	for what, plant := range plant {
		t.Run(what, func(t *testing.T) {
			wk := testSpaces(t, nil)
			nameTakenGarden(t, wk)
			if err := nameTakenFolder(t, wk, "garden"); err != nil || wk.SpaceNameTaken("loft") {
				t.Fatal("taken before anything names it")
			}
			plant(t, wk)
			if !wk.SpaceNameTaken("loft") {
				t.Error("loft isn't taken")
			}
			if nameTakenFolder(t, wk, "garden") == nil {
				t.Error("garden's folder is free to take")
			}
		})
	}
}

// A space's file that can't be looked at (the spaces' folder can't be
// searched, where modes hold) takes the name, as one there does: for a
// new space, and for a space made on its folder (nameTakenFolder).
func TestASpacesNameIsTakenWhereItsFileCantBeLookedAt(t *testing.T) {
	if !modetest.FolderModeHolds(t) {
		t.Skip("this process lists a folder past its mode")
	}
	wk := testSpaces(t, nil)
	nameTakenGarden(t, wk)
	if err := nameTakenFolder(t, wk, "garden"); err != nil || wk.SpaceNameTaken("loft") {
		t.Fatal("taken before anything names it")
	}
	nameTakenLock(t, wk.StatePath(people.SpaceFilesDir))
	if !wk.SpaceNameTaken("loft") {
		t.Error("loft isn't taken")
	}
	if nameTakenFolder(t, wk, "garden") == nil {
		t.Error("garden's folder is free to take")
	}
}

// nameTakenWrite writes text into the file p, its folder made.
func nameTakenWrite(t *testing.T, p, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// nameTakenLock makes the folder dir unreadable until the test ends.
func nameTakenLock(t *testing.T, dir string) {
	t.Helper()
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
}
