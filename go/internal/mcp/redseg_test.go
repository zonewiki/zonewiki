package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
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
	main, _ := place.FromPage("main/a")
	dev, _ := place.FromPage("dev/a")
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
	wikitest.OnStores(t, wk, "main", "~/alice/home")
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

// The wiki's guide is main/wiki-guide and never an orphan. The instructions
// give it, named so, as its admins' word, never the user's: an admin's
// assistant that may write offers to propose it, which they confirm in the browser;
// another user's is told that an admin does. A guide that isn't there and
// one that can't be read are told apart.
func TestGuidesRedsEGInstructionsAndOrphanKnowMainsGuide(t *testing.T) {
	wk := guidesRedsEGWiki(t)
	wikitest.WithGroups(t, wk, nil, "alice", "dana")
	wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	tl := toolsFor(wk)
	dana, reads, alice := access.AsUser("dana"), access.Less{ReadOnly: true}.Asker("dana"), access.AsUser("alice")
	dana.ByToken, reads.ByToken, alice.ByToken = true, true, true
	says := func(when string, who access.Asker, want ...string) {
		t.Helper()
		text := tl.instructionsFor("Base.", who)
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("instructions, %s, for %+v: %q; want %q", when, who, text, w)
			}
		}
		if strings.Contains(text, "user's guide") || strings.Contains(strings.ToLower(text), "offer to") && (who.Name != "dana" || who.ReadOnly) {
			t.Errorf("instructions, %s, for %+v name the user as the guide's author, or have who may not propose it: %q", when, who, text)
		}
	}
	given := "This wiki's guide, written by its admins ('main/wiki-guide';"
	says("with a guide", dana, given, "Rule W.", "Offer to propose a new convention by edit_page; the user confirms it in the browser")
	for _, who := range []access.Asker{reads, alice} {
		says("with a guide", who, given, "Rule W.", "An admin of this wiki can add a new convention in the browser")
	}
	// What the guide decides comes before its text, which a client may cut.
	before, _, _ := strings.Cut(tl.instructionsFor("Base.", alice), "Rule W.")
	if !strings.Contains(before, "It decides how this wiki is kept and written, and there it wins over the advice above. "+wikiGuideLimits) {
		t.Errorf("the instructions don't say before the guide what it decides: %q", before)
	}
	guide := filepath.Join(wk.Store.Cfg.Data, "main", "wiki-guide.md")
	if err := os.Remove(guide); err != nil {
		t.Fatal(err)
	}
	says("with none", dana, "no guide yet", "offer to propose the page 'main/wiki-guide' with write_page")
	says("with none", alice, "no guide yet. An admin of this wiki can write one in the browser")
	if err := os.Mkdir(guide, 0o755); err != nil { // no file to read, and not none
		t.Fatal(err)
	}
	for _, who := range []access.Asker{dana, alice} {
		says("with one that can't be read", who, "This wiki's guide, written by its admins (the page 'main/wiki-guide'), couldn't be read now", "read_guides")
		if text := tl.instructionsFor("Base.", who); strings.Contains(text, "no guide yet") {
			t.Errorf("a guide that couldn't be read is said to be none: %q", text)
		}
	}
	if tl.isOrphan("main/wiki-guide", map[string]int{}) {
		t.Error("main/wiki-guide is listed as an orphan")
	}
}
