package access

import "testing"

// A user's and a made space's homes are where the layout keeps them:
// IsPrivateHome, IsGroupHome and HomeFor answer for those slugs alone, the
// wiki's own home and a page beside a home none, nor an old wiki's
// spelling (spaces/~/alice/index) or a dirty one (~/Alice/home/index,
// ~/alice/Home/index: no one's, no words).
func TestLayoutHomesAreTheLayouts(t *testing.T) {
	t.Parallel()
	ac := placeSpacedAccess(t)
	const personal, journal, dev = "~/alice/home/index", "~/alice/journal/index", "dev/index"
	for _, slug := range []string{personal, journal} {
		if !ac.IsPrivateHome(slug) || ac.IsGroupHome(slug) {
			t.Errorf("%s: private home %v, group home %v; want true, false", slug, ac.IsPrivateHome(slug), ac.IsGroupHome(slug))
		}
	}
	if !ac.IsGroupHome(dev) || ac.IsPrivateHome(dev) {
		t.Errorf("%s: group home %v, private home %v; want true, false", dev, ac.IsGroupHome(dev), ac.IsPrivateHome(dev))
	}
	for slug, want := range map[string]string{personal: "private", journal: "private:journal", dev: "group:dev"} {
		if got, _ := ac.HomeFor(slug); got != want {
			t.Errorf("HomeFor(%s) = %q, want %q", slug, got, want)
		}
	}
	for _, slug := range []string{"main/index", "index", "spaces/~/alice/index", "spaces/dev/index",
		"~/Alice/home/index", "~/alice/Home/index", "~/alice/home/x", "dev/x"} {
		if got, _ := ac.HomeFor(slug); got != "" || ac.IsPrivateHome(slug) || ac.IsGroupHome(slug) {
			t.Errorf("%s: HomeFor %q, private home %v, group home %v; want none", slug, got, ac.IsPrivateHome(slug), ac.IsGroupHome(slug))
		}
	}
}

// A private space's own folder is told by the layout's folder (privateTop)
// and is alice's own top alone (OwnPrivateTop): bob is told nothing of it
// by that, and a made space's folder, a folder inside the private space
// and an old wiki's spelling are no private space's top.
func TestLayoutHomesPrivateTop(t *testing.T) {
	t.Parallel()
	ac := placeSpacedAccess(t)
	const journal = "~/alice/journal"
	if !ac.privateTop(journal) || !ac.OwnPrivateTop(AsUser("alice"), journal) {
		t.Errorf("%s: privateTop %v, alice's own %v; want both", journal, ac.privateTop(journal), ac.OwnPrivateTop(AsUser("alice"), journal))
	}
	if ac.OwnPrivateTop(AsUser("bob"), journal) {
		t.Errorf("%s: bob's own private space's top", journal)
	}
	for _, f := range []string{journal + "/sub", "dev", "spaces/dev", "spaces/~/alice/journal"} {
		if ac.privateTop(f) || ac.OwnPrivateTop(AsUser("alice"), f) {
			t.Errorf("%s: a private space's top", f)
		}
	}
}
