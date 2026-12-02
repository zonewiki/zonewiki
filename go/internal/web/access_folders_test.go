package web

import (
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/mcp"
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
		{mcp.For(wk).NotYours("private/carol/x", asker.Asker{Name: "bob", NoPrivate: true}), `"private/carol/x": private/ holds the users' private folders, and this connection wasn't given yours`},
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
