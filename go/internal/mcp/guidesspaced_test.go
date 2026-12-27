package mcp

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/wiki/wikitest"
)

// A guide is given word for word: a line "@other.md" names no guide, so
// it stays as written, wherever it leads (a page beside, a guide by its
// name, another space, no page's file, no page), and the page it names
// isn't given. The AGENTS.md at the top of the main space's folder is the
// wiki's guide's, for a page of any space; a guide such a line names is
// given for its own name, once.
func TestGuidesAreGivenWordForWord(t *testing.T) {
	const top = "# Top\n\n@style.md\n  @CLAUDE.md\n@../dev/x.md\n@sub.md\n@later.md\n\nRule T."
	const dev = "# Dev\n\n@rules.md\n@AGENTS.md\n\nRule D."
	wk := wikitest.New(t, map[string]string{
		"main/AGENTS": top + "\n", "main/CLAUDE": "@AGENTS.md\n", "main/style": "# Style\n\nRule S.\n", "main/sub.md/p": "# P\n", "main/zz": "# Z\n",
		"dev/AGENTS": dev + "\n", "dev/rules": "# Rules\n\nRule R.\n", "dev/x": "# X\n\nRule X.\n", "dev/zz": "# DZ\n",
	})
	wikitest.WithGroups(t, wk, nil, "alice:dev")
	wikis := []string{"main/AGENTS: " + top, "main/CLAUDE: @AGENTS.md"}
	for page, want := range map[string][]string{"main/zz": wikis, "dev/zz": append(slices.Clip(wikis), "dev/AGENTS: "+dev)} {
		found, err := toolsFor(wk).guidesFor(page, access.AsUser("alice"))
		var given []string
		for _, g := range found {
			given = append(given, g.slug+": "+g.text)
		}
		if err != nil || !slices.Equal(given, want) {
			t.Errorf("%s: %v, given:\n%q\nwant:\n%q", page, err, given, want)
		}
	}
}

// read_guides without a slug reads the wiki's guide, main/wiki-guide with
// a repository per space, never refused as a folder in no space; a
// connection without the main space reads it too, and no space's guide
// comes with it.
func TestGuidesSpacedNoSlugReadsTheWikisGuide(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/wiki-guide": "# Guide\n\nRule W.\n", "dev/AGENTS": "# Dev\n\nRule D.\n", "dev/zz": "# DZ\n"})
	wikitest.OnStores(t, wk, "main", "dev")
	wikitest.WithGroups(t, wk, nil, "alice:dev")
	devOnly := []string{"dev"}
	for _, who := range []asker.Asker{access.AsUser("alice"), access.Less{Spaces: &devOnly}.Asker("alice")} {
		out, err := toolsFor(wk).readGuides(storeReadsArgs(), "", who)
		if err != nil || !strings.Contains(out, "Rule W.") || strings.Contains(out, "Rule D.") {
			t.Errorf("%+v: read_guides without a slug: %v %.300q", who, err, out)
		}
	}
}

// read_guides of a folder of the main space whose page named "page" the
// wiki's guide pulls in is refused to an admin outside the main space in
// the words of one that isn't there: the page is every user's to read,
// the folder not.
func TestReadGuidesOfAFolderIsJudgedByItsPlaceNotByAPulledPage(t *testing.T) {
	wk, alice := unlistedAdminOutsideMain(t, map[string]string{
		"main/a": "# A\n", "main/wiki-guide": "# Guide\n\n@notes/page.md\n", "main/notes/page": "# Page\n", "main/notes/x": "# X\n",
	})
	if !wk.Access.CanSee(alice, "main/notes/page") {
		t.Fatal("the guide's page isn't alice's to read")
	}
	tl := toolsFor(wk)
	_, none := tl.readGuides(storeReadsArgs("slug", "main/nosuch/"), "", alice)
	out, err := tl.readGuides(storeReadsArgs("slug", "main/notes/"), "", alice)
	if none == nil || err == nil || err.Error() != strings.ReplaceAll(none.Error(), "nosuch", "notes") {
		t.Errorf("read_guides of main/notes: %.200q, %v; of a folder not there: %v", out, err, none)
	}
}
