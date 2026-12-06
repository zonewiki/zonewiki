package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// Where the users' and the groups' folders are is asked of place.go
// (UserFolder, GroupFolder, UsersFolder, GroupsFolder, InUsersFolder,
// InGroupsFolder, OwnerFolder, FolderOwner, its patterns): the paths,
// patterns and words built from its answers are pinned here as they are
// spelled, each with every case that could tell two ways of building them
// apart.

// What the commands and the settings say of private/ without users, as
// they said it.
func TestTheUsersFolderInTheCommandsWords(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+wiki.HashPassword("alice-pw")+"\n")
	wikitest.Rewrite(t, wk.ConfigPath(), "locale = fr\n")
	wk.ReloadSettings()
	if got := wk.SettingsError(); got != ".zone/config sets no users and no password now, which leaves the wiki without a login "+
		"(and private/ open to everyone): Zonewiki takes that only at its next start, "+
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
	if err := settingsfile.Write(filepath.Join(dir, ".zone", "config"), "[user alice]\npassword = "+wiki.HashPassword("alice-pw")+"\n"); err != nil {
		t.Fatal(err)
	}
	user := func(input string, args ...string) (string, string) {
		var out, errs bytes.Buffer
		userMain(wk, args, getenv, strings.NewReader(input), &out, &errs)
		return out.String(), errs.String()
	}
	if _, errs := user("", "remove", "alice"); errs != "zonewiki user: alice is the last user. Without users the wiki has no login and private/ is an "+
		"ordinary folder everyone sees. Remove them with --password to set the wiki's password instead, or with --open for no login.\n" {
		t.Errorf("remove the last: %q", errs)
	}
	if out, _ := user("wiki-password\nwiki-password\n", "remove", "alice", "--password"); !strings.Contains(out,
		"\nNo users now: the wiki's password signs in, and private/ is an ordinary folder.\n") {
		t.Errorf("remove the last, with a password: %q", out)
	}
	user("password\npassword\n", "add", "carol")
	if out, _ := user("", "remove", "carol", "--open"); !strings.Contains(out,
		"\nNo users and no password now: the wiki has no login, and private/ is an ordinary folder. "+
			"A running Zonewiki takes this only at its next start (restart it).\n") {
		t.Errorf("remove the last, open: %q", out)
	}
}
