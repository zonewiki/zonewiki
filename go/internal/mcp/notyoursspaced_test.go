package mcp

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki/wikitest"
)

// Under SpaceStores NotYours names the folders as that layout keeps them
// (main/, the spaces' at the wiki's top, the users' in ~/), never spaces/,
// and reads the slug as spelled: Dev/x, an unclean main/a/../x, a rel at
// the top and ~/Carol/x are no one's, answered as NoOnesFolder says,
// never with a space's words.
func TestNotYoursSpacedNamesTheLayoutsFolders(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\ngroups = dev, ops\n"+
		"[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	wikitest.OnSpaceStores(t, wk, "main", "dev", "ops", "~/alice/home", "~/bob/home")
	tl := For(wk)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	onlyDev := func() asker.Asker {
		dev := []string{"dev"}
		return access.Less{NoPrivate: true, Spaces: &dev}.Asker("alice")
	}()
	for _, c := range []struct {
		slug string
		who  asker.Asker
		want string
	}{
		{"x/y", alice, `"x/y": of the wiki's top, only the folders of the spaces you are in are yours to read or write (dev/, ops/)`},
		{"x/y", bob, `"x/y": the wiki's top holds the spaces' folders, which only a space's members see, and you are in no space`},
		{"main/plans", onlyDev, `"main/plans": main/ is the main space, which isn't among the spaces reached here; those are dev/`},
		{"main/plans", access.Less{NoPrivate: true, Spaces: &[]string{}}.Asker("alice"), `"main/plans": main/ is the main space, which isn't reached here, nor is any other space: only the wiki's guide is read`},
		{"~/bob/home/x", access.AsUser(""), `"~/bob/home/x": ~/ holds the users' private folders, which only their users see`},
		{"~/alice/home/x", bob, `"~/alice/home/x": of ~/, only your own folder ~/bob/home/ is yours to read or write`},
		{"~/alice/home/x", asker.Asker{Name: "bob", NoPrivate: true}, `"~/alice/home/x": ~/ holds the users' private folders, and this connection wasn't given yours`},
	} {
		if got := tl.NotYours(c.slug, c.who); got != c.want {
			t.Errorf("%s, %s:\n got %s\nwant %s", c.slug, c.who.Name, got, c.want)
		}
	}
	for _, slug := range []string{"Dev/x", "main/a/../x", "notes", "~/Carol/x"} {
		why, ok := wk.Pages.NoOnesFolder(slug)
		if got := tl.NotYours(slug, onlyDev); !ok || got != `"`+slug+`": `+why.String() {
			t.Errorf("%s: %q, want no one's (%v)", slug, got, ok)
		}
	}
}
