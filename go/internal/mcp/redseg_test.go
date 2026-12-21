package mcp

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// check_links' closest-slug guess (several pages of the link's last
// name) stays in the link's own space and is measured by the names
// inside it: from main, car/golf is guessed main's cars/golf; dev's
// x/golfing is no guess from devs' page of that name, whose rel only
// looks close by the space's key; nor is main's cars/golf for
// sports/golf, close only by main/ both start with.
func TestLinkGuessRedsEGStaysInTheLinksSpace(t *testing.T) {
	t.Parallel()
	main, _ := place.FromPage(place.SpaceStores, "main/a")
	dev, _ := place.FromPage(place.SpaceStores, "dev/a")
	for _, c := range []struct {
		f    place.From
		rel  string
		all  []string
		want string
	}{
		{main, "main/car/golf", []string{"dev/car/golf", "main/cars/golf", "main/sports/golf"}, " (maybe [[cars/golf]]?)"},
		{dev, "dev/x/golfing", []string{"devs/x/golfing", "main/golfing"}, ""},
		{main, "main/sports/golf", []string{"main/cars/golf", "dev/golf"}, ""},
	} {
		byBase := map[string][]string{}
		for _, p := range c.all {
			byBase[p[strings.LastIndex(p, "/")+1:]] = append(byBase[p[strings.LastIndex(p, "/")+1:]], p)
		}
		if got := linkSuggestion(c.f, c.rel, c.all, byBase); got != c.want {
			t.Errorf("%s among %q: %q; want %q", c.rel, c.all, got, c.want)
		}
	}
}

// guidesRedsEGWiki: a wiki kept a repository per space with the wiki's
// guide main/wiki-guide, a page in main and one in alice's home.
func guidesRedsEGWiki(t *testing.T) *wiki.Wiki {
	t.Helper()
	wk := wikitest.New(t, map[string]string{
		"main/wiki-guide": "# Guide\n\nRule W.\n", "main/zz": "# Z\n", "~/alice/home/p": "# P\n",
		"~/alice/home/notes/CLAUDE": "# Notes\n\nRule N.\n", "~/alice/home/notes/n": "# N\n",
	})
	wikitest.OnSpaceStores(t, wk, "main", "~/alice/home")
	wikitest.WithUsers(t, wk, "alice")
	return wk
}

// A page in ~/alice/home, whose way never passes main/, is asked the
// wiki's guide (the main space's folder's, for every slug): by the write
// check and by read_guides alike; a page in main is given it once; a
// page under a folder guide of alice's home is given the wiki's first,
// then the folder's.
func TestGuidesRedsEGTheWikisGuideForEveryPage(t *testing.T) {
	wk := guidesRedsEGWiki(t)
	tl, alice := toolsFor(wk), access.AsUser("alice")
	if err := tl.checkGuides(storeReadsArgs(), []string{"~/alice/home/q"}, alice); err == nil || !strings.Contains(err.Error(), "Rule W.") {
		t.Errorf("a write in alice's home: %v; want the wiki's guide asked", err)
	}
	out, err := tl.readGuides(storeReadsArgs("slug", "~/alice/home/p"), "", alice)
	if err != nil || strings.Count(out, "Rule W.") != 1 {
		t.Errorf("read_guides of alice's page: %v %.300q; want the wiki's guide once", err, out)
	}
	for _, slug := range []string{"main/zz", "~/alice/home/p"} {
		found, err := tl.guidesFor(slug, alice)
		if err != nil || len(found) != 1 || found[0].slug != "main/wiki-guide" {
			t.Errorf("guides of %s: %+v, %v; want main/wiki-guide once", slug, found, err)
		}
	}
	found, err := tl.guidesFor("~/alice/home/notes/n", alice)
	if err != nil || len(found) != 2 || found[0].slug != "main/wiki-guide" || found[1].slug != "~/alice/home/notes/CLAUDE" {
		t.Errorf("guides of alice's notes/n: %+v, %v; want main/wiki-guide, then her notes' CLAUDE", found, err)
	}
}

// With a repository per space the wiki's guide is main/wiki-guide: the
// instructions give it, named so, and it is never an orphan.
func TestGuidesRedsEGInstructionsAndOrphanKnowMainsGuide(t *testing.T) {
	tl := toolsFor(guidesRedsEGWiki(t))
	text := tl.instructionsFor("Base.")
	if !strings.Contains(text, "(the page 'main/wiki-guide';") || !strings.HasSuffix(text, "Rule W.") {
		t.Errorf("instructions: %q; want main/wiki-guide given and named", text)
	}
	if tl.isOrphan("main/wiki-guide", map[string]int{}) {
		t.Error("main/wiki-guide is listed as an orphan")
	}
}
