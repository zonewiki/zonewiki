package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/wiki/wikitest"
)

// Where the users' and the groups' folders are is asked of place.go
// (UserFolder, SpaceFolder, SpacesFolder, InUserFolder,
// InSpaceFolder, OwnerFolder, FolderOwner, its patterns): the paths,
// patterns and words built from its answers are pinned here as they are
// spelled, each with every case that could tell two ways of building them
// apart.

// What the commands and the settings say of spaces/ without users, as
// they said it.
func TestTheUsersFolderInTheCommandsWords(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n")
	wikitest.Rewrite(t, wk.ConfigPath(), "locale = fr\n")
	wk.ReloadSettings()
	if got := wk.SettingsError(); got != ".zone/config sets no users and no password now, which leaves the wiki without a login "+
		"(and spaces/ open to everyone): Zonewiki takes that only at its next start, "+
		"and where its history has users' changes only with no-login = yes (Zonewiki keeps its settings from before)" {
		t.Errorf("the reload: %q", got)
	}

	dir := t.TempDir()
	getenv := func(k string) string {
		if k == "ZONE_DATA" {
			return dir
		}
		return ""
	}
	if err := settingsfile.Write(filepath.Join(dir, ".zone", "config"), "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n"); err != nil {
		t.Fatal(err)
	}
	user := func(input string, args ...string) (string, string) {
		var out, errs bytes.Buffer
		userMain(wk, args, getenv, strings.NewReader(input), &out, &errs)
		return out.String(), errs.String()
	}
	// A wiki with users keeps one, --password and --open too.
	for _, args := range [][]string{{"remove", "alice"}, {"remove", "alice", "--password"}, {"remove", "alice", "--open"}} {
		if _, errs := user("wiki-password\nwiki-password\n", args...); errs != "zonewiki user: alice is the last user, and a wiki with users keeps one "+
			"(its spaces/ is theirs): add another first (zonewiki user add NAME), then remove alice.\n" {
			t.Errorf("%v: %q", args, errs)
		}
	}
}
