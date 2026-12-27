package spaces

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// A wiki in format 4 not named yet with users in its settings (NameNow
// in ReposFormat) is named: the main space's first
// list written, and its format stays 4, never noted as an older one.
func TestMadeWikiNamedAtStartKeepsFormat4(t *testing.T) {
	wk := namingReloadWiki(t)
	f := spacesMustParse(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n")
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	wk.StartSettings(s) // alice there, her home not made before the naming
	if err := wk.NameAtStart(store.NameNow); err != nil {
		t.Fatal(err)
	}
	if got := spacesFileText(t, wk, wk.StatePath(people.SpaceFilesDir, place.MainSpaceFile)); got != "members = everyone:writes, admins:owns\n" {
		t.Errorf("the main space's file: %q", got)
	}
	if got := spacesFileText(t, wk, wk.FormatPath()); got != strconv.Itoa(store.ReposFormat)+"\n" {
		t.Errorf("the format file: %q, want %d", got, store.ReposFormat)
	}
}

// A naming that can't go on is an error and leaves the wiki not named:
// where the history has a user's commit, nothing is written before it is seen,
// the main space's file neither; where that file can't be written (its
// folder is a file) or whether it was cut off can't be told, the error
// names the file that failed and the format isn't noted, else the wiki would be named
// with a main space that is no one's.
func TestMadeWikiNamingStoppedLeavesItUnnamed(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		set  func(t *testing.T, wk *spacesTestWiki)
		says string
	}{
		"a user's commit": {namingReloadUsersCommit, "maria made changes"},
		"the main space's file can't be written": {func(t *testing.T, wk *spacesTestWiki) {
			if err := os.WriteFile(wk.StatePath(people.SpaceFilesDir), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}, "the main space's first list can't be written: lstat "},
		"the log can't be read": {func(t *testing.T, wk *spacesTestWiki) {
			spacesWriteSpace(t, wk, place.MainSpaceFile, "")
			if err := os.Mkdir(wk.StatePath(people.SpacesLogName), 0o700); err != nil {
				t.Fatal(err)
			}
		}, "the main space's first list can't be written: .zone/spaces.log can't be read"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk := namingReloadWiki(t)
			c.set(t, wk)
			if err := wk.NameAtStart(store.NameNow); err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("the naming: %v, want an error saying %q", err, c.says)
			}
			if b, _ := os.ReadFile(wk.StatePath(people.SpaceFilesDir, place.MainSpaceFile)); len(b) != 0 {
				t.Error("the main space's file is written")
			}
			if got := spacesFileText(t, wk, wk.FormatPath()); got != namingReloadNotNamed {
				t.Errorf("the format file: %q, want %q", got, namingReloadNotNamed)
			}
		})
	}
}
