package access

import (
	"testing"

	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// layoutHomesAccess: spacesWiki (alice in dev) with alice's private space
// journal, put back under OneStore or split into the stores of SpaceStores.
func layoutHomesAccess(t *testing.T, l place.StoreLayout) *Access {
	t.Helper()
	ac := spacesWiki(t)
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	if l == place.OneStore {
		ac.SplitStores(place.OneStore, []storage.StoreKey{""})
	} else {
		ac.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev", "~/alice/home", "~/alice/journal"})
	}
	return ac
}

// layoutHomesRows: per layout the homes of alice's personal space, her
// private space journal and dev, a folder of each, the private space's
// folder, and spellings that are no one's home there: under SpaceStores
// the one repository's (spaces/~/alice/index) and a dirty one
// (~/Alice/home/index, ~/alice/Home/index: no one's, no words).
var layoutHomesRows = []struct {
	name                   string
	layout                 place.StoreLayout
	personal, journal, dev string // the homes
	journalFolder, devPage string
	notHomes               []string
}{
	{"OneStore", place.OneStore, "spaces/~/alice/index", "spaces/~/alice/journal/index", "spaces/dev/index",
		"spaces/~/alice/journal", "spaces/dev/x", []string{"index", "spaces/~/alice/x", "spaces/dev/x"}},
	{"SpaceStores", place.SpaceStores, "~/alice/home/index", "~/alice/journal/index", "dev/index",
		"~/alice/journal", "dev/x", []string{"main/index", "index", "spaces/~/alice/index", "spaces/dev/index",
			"~/Alice/home/index", "~/alice/Home/index", "~/alice/home/x", "dev/x"}},
}

// A user's and a made space's homes are where the layout keeps them:
// IsPrivateHome, IsGroupHome and HomeFor answer for those slugs alone, the
// wiki's own home and a page beside a home none, nor, under SpaceStores,
// the one repository's spelling or a dirty one.
func TestLayoutHomesAreTheLayouts(t *testing.T) {
	t.Parallel()
	for _, c := range layoutHomesRows {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ac := layoutHomesAccess(t, c.layout)
			for _, slug := range []string{c.personal, c.journal} {
				if !ac.IsPrivateHome(slug) || ac.IsGroupHome(slug) {
					t.Errorf("%s: private home %v, group home %v; want true, false", slug, ac.IsPrivateHome(slug), ac.IsGroupHome(slug))
				}
			}
			if !ac.IsGroupHome(c.dev) || ac.IsPrivateHome(c.dev) {
				t.Errorf("%s: group home %v, private home %v; want true, false", c.dev, ac.IsGroupHome(c.dev), ac.IsPrivateHome(c.dev))
			}
			for slug, want := range map[string]string{c.personal: "private", c.journal: "private:journal", c.dev: "group:dev"} {
				if got, _ := ac.HomeFor(slug); got != want {
					t.Errorf("HomeFor(%s) = %q, want %q", slug, got, want)
				}
			}
			for _, slug := range c.notHomes {
				if got, _ := ac.HomeFor(slug); got != "" || ac.IsPrivateHome(slug) || ac.IsGroupHome(slug) {
					t.Errorf("%s: HomeFor %q, private home %v, group home %v; want none", slug, got, ac.IsPrivateHome(slug), ac.IsGroupHome(slug))
				}
			}
		})
	}
}

// A private space's own folder is told by the layout's folder (privateTop)
// and is alice's own top alone (OwnPrivateTop): bob is told nothing of it
// by that, and a made space's folder, a folder inside the private space
// and, under SpaceStores, the one repository's spelling are no private
// space's top.
func TestLayoutHomesPrivateTop(t *testing.T) {
	t.Parallel()
	for _, c := range layoutHomesRows {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ac := layoutHomesAccess(t, c.layout)
			if !ac.privateTop(c.journalFolder) || !ac.OwnPrivateTop(AsUser("alice"), c.journalFolder) {
				t.Errorf("%s: privateTop %v, alice's own %v; want both", c.journalFolder,
					ac.privateTop(c.journalFolder), ac.OwnPrivateTop(AsUser("alice"), c.journalFolder))
			}
			if ac.OwnPrivateTop(AsUser("bob"), c.journalFolder) {
				t.Errorf("%s: bob's own private space's top", c.journalFolder)
			}
			for _, f := range []string{c.journalFolder + "/sub", "dev", "spaces/dev", "spaces/~/alice/journal"} {
				if f == c.journalFolder {
					continue
				}
				if ac.privateTop(f) || ac.OwnPrivateTop(AsUser("alice"), f) {
					t.Errorf("%s: a private space's top", f)
				}
			}
		})
	}
}
