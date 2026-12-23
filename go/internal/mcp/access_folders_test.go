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
		{For(wk).NotYours("x/y", access.AsUser("alice")), `"x/y": of the wiki's top, only the folders of the spaces you are in are yours to read or write (dev/, ops/)`},
		{For(wk).NotYours("Spaces/x", access.AsUser("carol")), `"Spaces/x": that folder is in no space's: pages are kept in main/, a space's folder or a user's under ~/`},
		{For(wk).NotYours("x/y", access.AsUser("bob")), `"x/y": the wiki's top holds the spaces' folders, which only a space's members see, and you are in no space`},
		{For(wk).NotYours("spaceſ/x/y", access.AsUser("bob")), `"spaceſ/x/y": that folder is in no space's: pages are kept in main/, a space's folder or a user's under ~/`}, // spaces/ is no folder of the wiki now
		{For(wk).NotYours("~/carol/home/x", access.AsUser("bob")), `"~/carol/home/x": of ~/, only your own folder ~/bob/home/ is yours to read or write`},
		{wk.Pages.NotYoursFolder("dev/x").String(), "that folder is in no space of yours"},
		{wk.Pages.NotYoursFolder("DEV/x").String(), "that folder is in no space's: pages are kept in main/, a space's folder or a user's under ~/"}, // a store's key as written
		{wk.Pages.NotYoursFolder("~/carol/home/x").String(), "that folder is in no space of yours"},
		{For(wk).NotYours("Dev/x", access.AsUser("bob")), `"Dev/x": that folder is in no space's: pages are kept in main/, a space's folder or a user's under ~/`},   // folded, no way into dev
		{For(wk).NotYours("Ops/x", access.AsUser("alice")), `"Ops/x": that folder is in no space's: pages are kept in main/, a space's folder or a user's under ~/`}, // not even for a member
		{wk.Pages.NotYoursFolder("Dev/x").String(), "that folder is in no space's: pages are kept in main/, a space's folder or a user's under ~/"},
		{wk.Pages.NotYoursFolder("MAIN/x").String(), "that folder is in no space's: pages are kept in main/, a space's folder or a user's under ~/"},
		{wk.Access.GroupHomeSlug("dev"), "dev/index"},
		{note, "\n\nWhere a page is kept is who sees it: ~/alice/home/ only this user, dev/, ops/"},
		{For(wk).GroupsNote(access.AsUser("bob")), "\n\nWhere a page is kept is who sees it: ~/bob/home/ only this user, main/ everyone who uses the wiki."},
		{For(wk).NotYours("~/carol/home/x", asker.Asker{Name: "bob", NoPrivate: true}), `"~/carol/home/x": ~/ holds the users' private folders, and this connection wasn't given yours`},
		{For(wk).NotYours("~/carol/home/x", access.AsUser("")), `"~/carol/home/x": ~/ holds the users' private folders, which only their users see`},
		{access.GroupHomeURL("dev"), "/groups/dev"},
		{place.OneStore.SpaceFolder("dev"), "spaces/dev"},
		{place.OneStore.UserFolder("carol"), "spaces/~/carol"},
		{wk.Access.PrivateFolder(access.AsUser("carol")), "~/carol/home"},
	} {
		if c.got != c.want {
			t.Errorf("%q, want %q", c.got, c.want)
		}
	}
	// A store's key in another case is no way into it: on a file system
	// that folds case, Dev/x would be dev's folder.
	for _, slug := range []string{"Dev/x", "DEV/x", "dev/../Dev/x"} {
		if bob := access.AsUser("bob"); wk.Access.CanSee(bob, slug) || wk.Access.CanWrite(bob, slug) {
			t.Errorf("bob, in no space, reaches %s", slug)
		}
	}
	for _, slug := range []string{"Dev/x", "MAIN/x", "Main/x"} {
		if alice := access.AsUser("alice"); wk.Access.CanSee(alice, slug) || wk.Access.CanWrite(alice, slug) {
			t.Errorf("alice reaches %s, a store's key in another case", slug)
		}
	}
}
