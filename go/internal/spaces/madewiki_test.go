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
// where an old folder holds a page, nothing is written before it is seen,
// the main space's file neither; where that file can't be written (its
// folder is a file), the format isn't noted, else the wiki would be named
// with a main space that is no one's.
func TestMadeWikiNamingStoppedLeavesItUnnamed(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		set  func(t *testing.T, wk *spacesTestWiki)
		says string
	}{
		"an old folder": {func(t *testing.T, wk *spacesTestWiki) { spacesWriteTestPage(t, wk, "groups/dev/plan.md") },
			"groups/dev holds a folder"},
		"the main space's file can't be written": {func(t *testing.T, wk *spacesTestWiki) {
			if err := os.WriteFile(wk.StatePath(people.SpaceFilesDir), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}, people.SpaceFileName(place.MainSpaceFile) + " can't be written"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk := namingReloadWiki(t)
			c.set(t, wk)
			if err := wk.NameAtStart(store.NameNow); err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("the naming: %v, want an error saying %q", err, c.says)
			}
			if _, err := os.Lstat(wk.StatePath(people.SpaceFilesDir, place.MainSpaceFile)); err == nil {
				t.Error("the main space's file is written")
			}
			if got := spacesFileText(t, wk, wk.FormatPath()); got != namingReloadNotNamed {
				t.Errorf("the format file: %q, want %q", got, namingReloadNotNamed)
			}
		})
	}
}
