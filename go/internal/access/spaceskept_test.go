package access

// The spaces the settings keep (SpacesKept), the spaces' files they
// couldn't read (SpaceFilesUnread), and LockSpaceFile where the space's
// folder can't be made.

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// spacesKeptSettings: a wiki folder's settings with alice and bob and
// the spaces' files given (name in .zone/spaces/ → text), read as a
// command reads them (store.SettingsIn).
func spacesKeptSettings(t *testing.T, spaceFiles map[string]string) *people.Settings {
	t.Helper()
	dir := t.TempDir()
	state := filepath.Join(dir, people.StateDirName)
	files := map[string]string{"config": "[user bob]\npassword = " + people.HashPassword("bob") +
		"\n[user alice]\npassword = " + people.HashPassword("alice") + "\n"}
	for name, text := range spaceFiles {
		files[filepath.Join(people.SpaceFilesDir, name)] = text
	}
	for name, text := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(state, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(state, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := store.SettingsIn(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The main space, each user's, each made space with a file (one that
// can't be read too), each private space: A–Z within each; of the
// files, the one that can't be read named. None for no settings.
func TestSpacesKeptNamesEachSpaceTheSettingsKeep(t *testing.T) {
	t.Parallel()
	s := spacesKeptSettings(t, map[string]string{"ops": "members = alice:owns\n", "dev": "nonsense = 1\n",
		"~alice/journal": "title = Journal\n", "~bob/scrap": "title = Scrap\n"})
	want := []place.Place{place.Everyone(), {Kind: place.OfUser, Name: "alice"}, {Kind: place.OfUser, Name: "bob"},
		SpacePlace("dev"), SpacePlace("ops"),
		{Kind: place.OfUser, Name: "alice", Space: "journal"}, {Kind: place.OfUser, Name: "bob", Space: "scrap"}}
	if got := SpacesKept(s); !slices.Equal(got, want) {
		t.Errorf("SpacesKept:\n got %+v\nwant %+v", got, want)
	}
	if got := SpaceFilesUnread(s); !slices.Equal(got, []string{".zone/spaces/dev"}) {
		t.Errorf("SpaceFilesUnread %q, want .zone/spaces/dev", got)
	}
	if SpacesKept(nil) != nil || SpaceFilesUnread(nil) != nil {
		t.Error("no settings: spaces kept or files unread named")
	}
}

// Where the space's folder can't be made, LockSpaceFile says so and lets
// the settings lock's shared hold go: the settings lock is free after.
func TestLockSpaceFileLetsTheSettingsGoWhereItFails(t *testing.T) {
	ac := testAccess(t, nil)
	if err := os.MkdirAll(ac.StatePath(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ac.StatePath(people.SpaceFilesDir, "blocked"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ac.LockSpaceFile("blocked/x"); err == nil {
		t.Fatal("a space's folder under a file: locked")
	}
	took := make(chan error, 1)
	go func() {
		h, err := ac.LockSettings()
		if err == nil {
			h.Unlock()
		}
		took <- err
	}()
	select {
	case err := <-took:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the settings lock still held after LockSpaceFile failed")
	}
}
