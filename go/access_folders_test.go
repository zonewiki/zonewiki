package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/mcp"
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

// What is said of a group's or a user's folder in words, as it was said.
func TestTheKeptFoldersInWords(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+wiki.HashPassword("alice-pw")+"\ngroups = dev, ops\n"+
		"[user bob]\npassword = "+wiki.HashPassword("bob-pw")+"\n[user carol]\npassword = "+wiki.HashPassword("carol-pw")+"\ngroups = ops\n")
	note, _, _ := strings.Cut(mcp.For(wk).GroupsNote(wiki.AsUser("alice")), " the people")
	for _, c := range []struct{ got, want string }{
		{wiki.GroupTakenMsg("dev").String(), "The name dev is taken (by a group, a folder in groups/ or a task list that is for it, now or before). Choose another."},
		{web(wk).groupsDone(wiki.AsUser("alice"), "renamed", "dev", ""), "The group is called dev now. Its people see its pages and its lists as before: " +
			"what was for it is for @dev (its folder is groups/dev/)."},
		{mcp.For(wk).NotYours("groups/x/y", wiki.AsUser("alice")), `"groups/x/y": of groups/, only the folders of the groups you are in are yours to read or write (groups/dev/, groups/ops/)`},
		{mcp.For(wk).NotYours("Groups/x", wiki.AsUser("carol")), `"Groups/x": of groups/, only the folders of the groups you are in are yours to read or write (groups/ops/)`},
		{mcp.For(wk).NotYours("groups/x/y", wiki.AsUser("bob")), `"groups/x/y": groups/ holds the groups' folders, which only a group's members see, and you are in no group`},
		{mcp.For(wk).NotYours("groupſ/x/y", wiki.AsUser("bob")), `"groupſ/x/y": of private/, only your own folder private/bob/ is yours to read or write`}, // ToLower keeps ſ
		{mcp.For(wk).NotYours("private/carol/x", wiki.AsUser("bob")), `"private/carol/x": of private/, only your own folder private/bob/ is yours to read or write`},
		{wk.NotYoursFolder("groups/dev/x").String(), "that folder is a group's you aren't in"},
		{wk.NotYoursFolder("GROUPS").String(), "that folder is a group's you aren't in"},
		{wk.NotYoursFolder("private/carol/x").String(), "that folder is another user's"},
		{wiki.GroupHomeSlug("dev"), "groups/dev/index"},
		{note, "\n\nWhere a page is kept is who sees it: private/alice/ only this user, groups/dev/, groups/ops/"},
		{mcp.For(wk).GroupsNote(wiki.AsUser("bob")), ""},
		{mcp.For(wk).NotYours("private/carol/x", wiki.Asker{Name: "bob", NoPrivate: true}), `"private/carol/x": private/ holds the users' private folders, and this connection wasn't given yours`},
		{mcp.For(wk).NotYours("private/carol/x", wiki.AsUser("")), `"private/carol/x": private/ holds the users' private folders, which only their users see`},
		{wiki.GroupHomeURL("dev"), "/groups/dev"},
		{wiki.GroupFolder("dev"), "groups/dev"},
		{wiki.UserFolder("carol"), "private/carol"},
		{wk.PrivateFolder(wiki.AsUser("carol")), "private/carol"},
	} {
		if c.got != c.want {
			t.Errorf("%q, want %q", c.got, c.want)
		}
	}
}

// What the commands and the settings say of private/ without users, as
// they said it.
func TestTheUsersFolderInTheCommandsWords(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+wiki.HashPassword("alice-pw")+"\n")
	wikitest.Rewrite(t, wk.ConfigPath(), "locale = fr\n")
	wk.ReloadSettings()
	if got := wk.SettingsError(); got != ".zone/config sets no users and no password now, which leaves the wiki without a login "+
		"(and private/ open to everyone): Zonewiki takes that only at its next start (Zonewiki keeps its settings from before)" {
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
