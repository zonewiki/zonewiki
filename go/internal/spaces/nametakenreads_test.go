package spaces

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
)

// A name a watch names is taken (watchesName): the test below holds that
// a watch file that can't be read takes it too, not that none ever does.
func TestASpacesNameIsTakenByAWatchOfItsFolder(t *testing.T) {
	wk := testSpaces(t, nil)
	if wk.SpaceNameTaken("garden") {
		t.Fatal("taken before anything names it")
	}
	nameTakenWrite(t, filepath.Join(wk.StatePath("watch"), "bob.json"), `{"watch":{"spaces/Garden/plan":1}}`)
	if !wk.SpaceNameTaken("garden") {
		t.Error("a watch of a page in its folder: the name isn't taken")
	}
}

// What SpaceNameTaken can't read takes the name, so a new space never
// gets an old one's connection limits or watches past a read that failed
// (grantsName, watchesName): a grants file that can't be read, a watch
// file that can't be read, and the watch folder that can't be listed
// (where modes hold); FolderFreeToTake refuses the folder alike.
func TestASpacesNameIsTakenWhereWhatNamesItCantBeRead(t *testing.T) {
	plant := map[string]func(t *testing.T, wk *spacesTestWiki){
		"grants file": func(t *testing.T, wk *spacesTestWiki) {
			nameTakenWrite(t, wk.GrantsPath(), "{not json")
		},
		"watch file": func(t *testing.T, wk *spacesTestWiki) {
			nameTakenWrite(t, filepath.Join(wk.StatePath("watch"), "bob.json"), "{not json")
		},
		"watch folder": func(t *testing.T, wk *spacesTestWiki) {
			if !modetest.FolderModeHolds(t) {
				t.Skip("this process lists a folder past its mode")
			}
			nameTakenWrite(t, filepath.Join(wk.StatePath("watch"), "bob.json"), "{}")
			nameTakenLock(t, wk.StatePath("watch"))
		},
	}
	for what, plant := range plant {
		t.Run(what, func(t *testing.T) {
			wk := testSpaces(t, nil)
			spacesPutFile(t, wk, "spaces/garden/plan.md", []byte("# Plan\n"))
			if !wk.FolderFreeToTake("garden") || wk.SpaceNameTaken("loft") {
				t.Fatal("taken before anything names it")
			}
			plant(t, wk)
			if !wk.SpaceNameTaken("loft") {
				t.Error("loft isn't taken")
			}
			if wk.FolderFreeToTake("garden") {
				t.Error("garden's folder is free to take")
			}
		})
	}
}

// A space's file that can't be looked at (the spaces' folder can't be
// searched, where modes hold) takes the name, as one there does: for a
// new space, and for a space made on its folder (FolderFreeToTake).
func TestASpacesNameIsTakenWhereItsFileCantBeLookedAt(t *testing.T) {
	if !modetest.FolderModeHolds(t) {
		t.Skip("this process lists a folder past its mode")
	}
	wk := testSpaces(t, nil)
	spacesPutFile(t, wk, "spaces/garden/plan.md", []byte("# Plan\n"))
	if !wk.FolderFreeToTake("garden") || wk.SpaceNameTaken("loft") {
		t.Fatal("taken before anything names it")
	}
	nameTakenLock(t, wk.StatePath(people.SpaceFilesDir))
	if !wk.SpaceNameTaken("loft") {
		t.Error("loft isn't taken")
	}
	if wk.FolderFreeToTake("garden") {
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
