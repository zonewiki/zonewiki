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
	wikitest.Rewrite(t, wk.Store.ConfigPath(), "locale = fr\n")
	wk.Spaces.ReloadSettings()
	if got := wk.Store.SettingsError(); got != ".zone/config names no user now: a wiki that has users keeps at least one "+
		"(its files are theirs in format 2), so Zonewiki keeps the settings it had. "+
		"Restore .zone/config from a backup, or add a user (zonewiki user add NAME) (Zonewiki keeps its settings from before)" {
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
	// A wiki with users keeps one.
	if _, errs := user("", "remove", "alice"); errs != "zonewiki user: alice is the last user, and a wiki with users keeps one "+
		"(its spaces/ is theirs): add another first (zonewiki user add NAME), then remove alice.\n" {
		t.Errorf("remove alice: %q", errs)
	}
}
