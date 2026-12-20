package mcp

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/wiki/wikitest"
)

// Where the users' and the groups' folders are is asked of place.go
// (UserFolder, SpaceFolder, SpacesFolder, InUserFolder,
// InSpaceFolder, OwnerFolder, FolderOwner, its patterns): the paths,
// patterns and words built from its answers are pinned here as they are
// spelled, each with every case that could tell two ways of building them
// apart.

// What is said of a group's or a user's folder in words, as it was said.
func TestTheKeptFoldersInWords(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\ngroups = dev, ops\n"+
		"[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n[user carol]\npassword = "+people.HashPassword("carol-pw")+"\ngroups = ops\n")
	note, _, _ := strings.Cut(For(wk).GroupsNote(access.AsUser("alice")), " the people")
	for _, c := range []struct{ got, want string }{
		{For(wk).NotYours("spaces/x/y", access.AsUser("alice")), `"spaces/x/y": of spaces/, only the folders of the spaces you are in are yours to read or write (spaces/dev/, spaces/ops/)`},
		{For(wk).NotYours("Spaces/x", access.AsUser("carol")), `"Spaces/x": of spaces/, only the folders of the spaces you are in are yours to read or write (spaces/ops/)`},
		{For(wk).NotYours("spaces/x/y", access.AsUser("bob")), `"spaces/x/y": spaces/ holds the spaces' folders, which only a space's members see, and you are in no space`},
		{For(wk).NotYours("spaceſ/x/y", access.AsUser("bob")), `"spaceſ/x/y": of spaces/, only your own folder spaces/~/bob/ is yours to read or write`}, // ToLower keeps ſ
		{For(wk).NotYours("spaces/~/carol/x", access.AsUser("bob")), `"spaces/~/carol/x": of spaces/, only your own folder spaces/~/bob/ is yours to read or write`},
		{wk.Pages.NotYoursFolder("spaces/dev/x").String(), "that folder is a space's you aren't in"},
		{wk.Pages.NotYoursFolder("SPACES/dev").String(), "that folder is a space's you aren't in"},
		{wk.Pages.NotYoursFolder("spaces/~/carol/x").String(), "that folder is another user's"},
		{wk.Access.GroupHomeSlug("dev"), "spaces/dev/index"},
		{note, "\n\nWhere a page is kept is who sees it: spaces/~/alice/ only this user, spaces/dev/, spaces/ops/"},
		{For(wk).GroupsNote(access.AsUser("bob")), ""},
		{For(wk).NotYours("spaces/~/carol/x", asker.Asker{Name: "bob", NoPrivate: true}), `"spaces/~/carol/x": spaces/ holds the users' private folders, and this connection wasn't given yours`},
		{For(wk).NotYours("spaces/~/carol/x", access.AsUser("")), `"spaces/~/carol/x": spaces/ holds the users' private folders, which only their users see`},
		{access.GroupHomeURL("dev"), "/groups/dev"},
		{place.OneStore.SpaceFolder("dev"), "spaces/dev"},
		{place.OneStore.UserFolder("carol"), "spaces/~/carol"},
		{wk.Access.PrivateFolder(access.AsUser("carol")), "spaces/~/carol"},
	} {
		if c.got != c.want {
			t.Errorf("%q, want %q", c.got, c.want)
		}
	}
}
