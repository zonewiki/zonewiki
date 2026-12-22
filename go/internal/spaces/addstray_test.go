package spaces

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
)

// addStrayWiki: wk, on format 4 (a store per space), with the user alice,
// its page store opened.
func addStrayWiki(t *testing.T, wk *spacesTestWiki) *spacesTestWiki {
	t.Helper()
	if wk.Layout() != place.SpaceStores {
		t.Fatalf("the test wiki's layout is %v, not a store per space", wk.Layout())
	}
	wk.PageStore()
	wk.Settings().Users = map[string]*people.User{"alice": {Name: "alice"}}
	return wk
}

// On format 4 where git keeps a repository per space, what lies at a
// space's place on disk (a top folder no store keeps yet: one holding a
// page, an empty one) takes the name, on the host's command and on the
// web's "make a space" alike: its files never become a new space's. Nor
// is it a folder to make the space on with --existing-folder, since no
// repository would be made in it (its store couldn't be opened).
func TestAddStrayFolderTakesTheNameOnGitFormat4(t *testing.T) {
	spacesOnDiskOnly(t, "a folder at a space's place, which only a disk keeps")
	wk := addStrayWiki(t, spacesSpacedWikiOn(t, nil, "main"))
	if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "stray"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, "stray", "page.md"), []byte("# P\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "bare"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"stray", "bare"} {
		if !wk.SpaceNameTaken(name) || wk.FolderFreeToTake(name) {
			t.Errorf("%s: taken %v, free to take %v; want taken, not free", name, wk.SpaceNameTaken(name), wk.FolderFreeToTake(name))
		}
		for _, existing := range []bool{false, true} {
			if _, err := wk.MakeSpaceOnHost(name, entries(t, wk, "alice:owns"), existing); err == nil {
				t.Errorf("%s made by the host (--existing-folder %v)", name, existing)
			}
		}
		if _, err := wk.MakeSpaceOp(access.AsUser("alice"), name, "", nil); !spacesRefusedWith(err, refusal.RefusedExists) {
			t.Errorf("%s made on the web: %v, want refused as taken", name, err)
		}
		if _, ok := wk.Space(name); ok {
			t.Errorf("%s has a space's file", name)
		}
	}
	if _, err := wk.MakeSpaceOp(access.AsUser("alice"), "fresh", "", nil); err != nil {
		t.Errorf("nothing at the space's place: %v", err)
	}
}

// A top folder that can't be listed leaves untold what lies at a space's
// place: the name is refused as taken, never made as though nothing lay
// there.
func TestAddStrayTopUnlistedTakesTheName(t *testing.T) {
	spacesOnDiskOnly(t, "a folder that can't be listed")
	if !modetest.FolderModeHolds(t) {
		t.Skip("this process lists a folder past its mode")
	}
	wk := addStrayWiki(t, spacesSpacedWikiOn(t, nil, "main"))
	if err := os.Chmod(wk.Cfg.Data, 0o300); err != nil { // entered, not listed
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(wk.Cfg.Data, 0o700) })
	if _, err := wk.MakeSpaceOnHost("fresh", entries(t, wk, "alice:owns"), false); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("made where the top can't be listed: %v, want refused as taken", err)
	}
	if err := os.Chmod(wk.Cfg.Data, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.MakeSpaceOnHost("fresh", entries(t, wk, "alice:owns"), false); err != nil {
		t.Errorf("the top listed again: %v", err)
	}
}

// The folder spaces/ at a format-4 wiki's top is a stray one, no place of
// a space: spaces/dev/ takes no name of the space dev, whose place is
// dev/, and stays as it is. A space called spaces isn't made on it: the
// name is reserved, with such a folder or without.
func TestAddStrayOldSpacesFolderTakesNoName(t *testing.T) {
	spacesOnDiskOnly(t, "a stray folder at the top, which only a disk keeps")
	wk := addStrayWiki(t, spacesSpacedWikiOn(t, nil, "main"))
	page := filepath.Join(wk.Cfg.Data, "spaces", "dev", "p.md")
	if err := os.MkdirAll(filepath.Dir(page), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(page, []byte("# P\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.MakeSpaceOnHost("dev", entries(t, wk, "alice:owns"), false); err != nil {
		t.Errorf("dev beside a stray spaces/dev/: %v", err)
	}
	if _, err := wk.MakeSpaceOnHost("spaces", entries(t, wk, "alice:owns"), false); !spacesRefusedWith(err, refusal.RefusedInvalid) {
		t.Errorf("a space called spaces: %v, want refused as reserved", err)
	}
	if text, err := os.ReadFile(page); err != nil || string(text) != "# P\n" {
		t.Errorf("the stray page: %q, %v", text, err)
	}
}

// A top folder whose name is a space's in another case (Dev/ for dev)
// takes the name: on a disk that ignores case it is the space's place.
func TestAddStrayFolderInAnotherCaseTakesTheName(t *testing.T) {
	spacesOnDiskOnly(t, "a folder at a space's place, which only a disk keeps")
	wk := addStrayWiki(t, spacesSpacedWikiOn(t, nil, "main"))
	if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "Dev"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Taken; with --existing-folder, no folder to take.
	for existing, kind := range map[bool]refusal.Refusal{false: refusal.RefusedExists, true: refusal.RefusedInvalid} {
		if _, err := wk.MakeSpaceOnHost("dev", entries(t, wk, "alice:owns"), existing); !spacesRefusedWith(err, kind) {
			t.Errorf("dev beside Dev/ (--existing-folder %v): %v, want refusal kind %v", existing, err, kind)
		}
	}
}

// On SQLite (format 4's paths, the wiki kept whole in its database) the
// database says what lies in a space's folder, not the disk: pages it
// keeps at dev/ with no space's file are a folder to make the space on
// with --existing-folder; a bare folder on disk at barn/, which the
// database doesn't keep, is none.
func TestAddStraySQLiteTakesWhatItsDatabaseKeeps(t *testing.T) {
	wk := addStrayWiki(t, spacesOnSQLite(t))
	text := "# P\n"
	spacesSQLiteLand(t, wk, "alice", "dev/p.md", &text)
	if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "barn"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !wk.FolderFreeToTake("dev") || wk.FolderFreeToTake("barn") {
		t.Errorf("free to take: dev %v, barn %v; want dev alone", wk.FolderFreeToTake("dev"), wk.FolderFreeToTake("barn"))
	}
	if _, err := wk.MakeSpaceOnHost("dev", entries(t, wk, "alice:owns"), true); err != nil {
		t.Errorf("--existing-folder on dev/'s pages: %v", err)
	}
}
