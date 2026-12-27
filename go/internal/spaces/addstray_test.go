package spaces

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store/storetest"
)

// addStrayWiki: wk, on format 4 (a store per space), with the user alice,
// its page store opened.
func addStrayWiki(t *testing.T, wk *spacesTestWiki) *spacesTestWiki {
	t.Helper()
	wk.PageStore()
	wk.Settings().Users = map[string]*people.User{"alice": {Name: "alice"}}
	storetest.FileSettings(t, wk.Store.ConfigPath(), wk.Store.Settings())
	return wk
}

// On format 4 where git keeps a repository per space, what lies at a
// space's place on disk (a top folder no store keeps yet: one holding a
// page, an empty one) takes the name, on the host's command and on the
// web's "make a space" alike: its files never become a new space's.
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
		if !wk.SpaceNameTaken(name) {
			t.Errorf("%s isn't taken", name)
		}
		if _, err := wk.MakeSpaceOnHost(name, entries(t, wk, "alice:owns")); !spacesRefusedWith(err, refusal.RefusedExists) {
			t.Errorf("%s made by the host: %v, want refused as taken", name, err)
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
	if _, err := wk.MakeSpaceOnHost("fresh", entries(t, wk, "alice:owns")); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("made where the top can't be listed: %v, want refused as taken", err)
	}
	if err := os.Chmod(wk.Cfg.Data, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.MakeSpaceOnHost("fresh", entries(t, wk, "alice:owns")); err != nil {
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
	if _, err := wk.MakeSpaceOnHost("dev", entries(t, wk, "alice:owns")); err != nil {
		t.Errorf("dev beside a stray spaces/dev/: %v", err)
	}
	if _, err := wk.MakeSpaceOnHost("spaces", entries(t, wk, "alice:owns")); !spacesRefusedWith(err, refusal.RefusedInvalid) {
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
	if _, err := wk.MakeSpaceOnHost("dev", entries(t, wk, "alice:owns")); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("dev beside Dev/: %v, want refused as taken", err)
	}
}
