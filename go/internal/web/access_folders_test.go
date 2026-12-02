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
// (UserFolder, GroupFolder, SpaceFolder, SpacesFolder, InUserFolder,
// InGroupFolder, OwnerFolder, FolderOwner, its patterns): the paths,
// patterns and words built from its answers are pinned here as they are
// spelled, each with every case that could tell two ways of building them
// apart.

// What is said of a group's or a user's folder in words, as it was said.
func TestTheKeptFoldersInWords(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+wiki.HashPassword("alice-pw")+"\ngroups = dev, ops\n"+
		"[user bob]\npassword = "+wiki.HashPassword("bob-pw")+"\n[user carol]\npassword = "+wiki.HashPassword("carol-pw")+"\ngroups = ops\n")
	note, _, _ := strings.Cut(mcp.For(wk).GroupsNote(wiki.AsUser("alice")), " the people")
	for _, c := range []struct{ got, want string }{
		{wiki.GroupTakenMsg("dev").String(), "The name dev is taken (by a group, a folder in spaces/ or a task list that is for it, now or before). Choose another."},
		{web(wk).groupsDone(wiki.AsUser("alice"), "renamed", "dev", ""), "The group is called dev now. Its people see its pages and its lists as before: " +
			"what was for it is for @dev (its folder is spaces/dev/)."},
		{mcp.For(wk).NotYours("spaces/x/y", wiki.AsUser("alice")), `"spaces/x/y": of spaces/, only the folders of the groups you are in are yours to read or write (spaces/dev/, spaces/ops/)`},
		{mcp.For(wk).NotYours("Spaces/x", wiki.AsUser("carol")), `"Spaces/x": of spaces/, only the folders of the groups you are in are yours to read or write (spaces/ops/)`},
		{mcp.For(wk).NotYours("spaces/x/y", wiki.AsUser("bob")), `"spaces/x/y": spaces/ holds the groups' folders, which only a group's members see, and you are in no group`},
		{mcp.For(wk).NotYours("spaceſ/x/y", wiki.AsUser("bob")), `"spaceſ/x/y": of spaces/, only your own folder spaces/~bob/ is yours to read or write`}, // ToLower keeps ſ
		{mcp.For(wk).NotYours("spaces/~carol/x", wiki.AsUser("bob")), `"spaces/~carol/x": of spaces/, only your own folder spaces/~bob/ is yours to read or write`},
		{wk.NotYoursFolder("spaces/dev/x").String(), "that folder is a group's you aren't in"},
		{wk.NotYoursFolder("SPACES/dev").String(), "that folder is a group's you aren't in"},
		{wk.NotYoursFolder("spaces/~carol/x").String(), "that folder is another user's"},
		{wiki.GroupHomeSlug("dev"), "spaces/dev/index"},
		{note, "\n\nWhere a page is kept is who sees it: spaces/~alice/ only this user, spaces/dev/, spaces/ops/"},
		{mcp.For(wk).GroupsNote(wiki.AsUser("bob")), ""},
		{mcp.For(wk).NotYours("spaces/~carol/x", asker.Asker{Name: "bob", NoPrivate: true}), `"spaces/~carol/x": spaces/ holds the users' private folders, and this connection wasn't given yours`},
		{mcp.For(wk).NotYours("spaces/~carol/x", wiki.AsUser("")), `"spaces/~carol/x": spaces/ holds the users' private folders, which only their users see`},
		{wiki.GroupHomeURL("dev"), "/groups/dev"},
		{wiki.GroupFolder("dev"), "spaces/dev"},
		{wiki.UserFolder("carol"), "spaces/~carol"},
		{wk.PrivateFolder(wiki.AsUser("carol")), "spaces/~carol"},
	} {
		if c.got != c.want {
			t.Errorf("%q, want %q", c.got, c.want)
		}
	}
}
