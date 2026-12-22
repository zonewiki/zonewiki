package mcp

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/wiki/wikitest"
)

// linkMissesAsked6b2b: a sees and an isPage over the rels seen and pages
// given, and every question each was asked, in order.
func linkMissesAsked6b2b(seen, pages []string) (sees, isPage func(string) bool, asked *[]string) {
	asked = &[]string{}
	sees = func(rel string) bool {
		*asked = append(*asked, "sees "+rel)
		return slices.Contains(seen, rel)
	}
	isPage = func(rel string) bool {
		*asked = append(*asked, "page "+rel)
		if !slices.Contains(seen, rel) {
			panic("asked whether " + rel + " is a page before it was seen")
		}
		return slices.Contains(pages, rel)
	}
	return sees, isPage, asked
}

// Under SpaceStores (a From handed in) a link's rel is asked of sees
// before anything else: one the reader may not see is never reported and
// no page there is asked of. A wikilink is missing where no candidate is
// a page; one that names no space, an href above the space's top, is
// reported by its text with nothing asked.
func TestLinkMissesAskSeesFirst(t *testing.T) {
	t.Parallel()
	dev, _ := place.FromPage(place.SpaceStores, "dev/p")
	text := "[[Meeting Notes]] [[Gone]] [[/secret/Plan]] [[/nowhere]] [a](sub/b.md) [c](/page/secret/c) [d](../../x.md)"
	sees, isPage, asked := linkMissesAsked6b2b(
		[]string{"dev/Meeting Notes", "dev/meeting-notes", "dev/gone", "dev/sub/b"},
		[]string{"dev/Meeting Notes"})
	got := linkMisses(text, text, dev, sees, isPage)
	want := map[string]string{"[[Gone]]": "dev/gone", "[[/nowhere]]": "", "[a](sub/b.md)": "dev/sub/b", "[d](../../x.md)": ""}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("missing: %v; want %v", got, want)
	}
	for _, q := range *asked {
		if q == "page secret/Plan" || q == "page secret/plan" || q == "page secret/c" {
			t.Errorf("asked %q of a rel the reader may not see", q)
		}
	}
	if !slices.Contains(*asked, "sees secret/plan") || !slices.Contains(*asked, "sees secret/c") {
		t.Errorf("the hidden links' rels weren't asked of sees: %q", *asked)
	}
	if keys := slices.Sorted(maps.Keys(got)); slices.Contains(keys, "[[/secret/Plan]]") {
		t.Errorf("a link the reader may not see is reported: %q", keys)
	}
}

// check_links' suggestion is the guessed page written as a link from the
// page the broken link is on: inside its space bare, from another
// "/key/inner"; none for a link that resolves to none.
func TestLinkSuggestionWritesFromThePage(t *testing.T) {
	t.Parallel()
	all := []string{"dev/idea", "main/home"}
	byBase := map[string][]string{"idea": {"dev/idea"}, "home": {"main/home"}}
	dev, _ := place.FromPage(place.SpaceStores, "dev/p")
	main, _ := place.FromPage(place.SpaceStores, "main/p")
	one, _ := place.FromPage(place.OneStore, "dev/p")
	for _, c := range []struct {
		f         place.From
		rel, want string
	}{
		{dev, "dev/ideas/idea", " (maybe [[idea]]?)"},
		{main, "main/Idea", " (maybe [[/dev/idea]]?)"},
		{main, "", ""},
		{main, "main/zzzzzzzzzzzz", ""},
		{one, "old/Idea", " (maybe [[dev/idea]]?)"},
	} {
		if got := linkSuggestion(c.f, c.rel, all, byBase); got != c.want {
			t.Errorf("linkSuggestion(%+v, %q): %q; want %q", c.f, c.rel, got, c.want)
		}
	}
}

// The guess is matched by the rel with only the part inside its space
// slugged: a private space's key keeps its "~", so a page of another
// space whose name merely looks like the key slugged doesn't win.
func TestLinkSuggestionKeepsTheSpacesKey(t *testing.T) {
	t.Parallel()
	all := []string{"~/alice/home/notes", "alice/home/notez-1"}
	byBase := map[string][]string{"notes": {"~/alice/home/notes"}, "notez-1": {"alice/home/notez-1"}}
	home, ok := place.FromPage(place.SpaceStores, "~/alice/home/p")
	if !ok {
		t.Fatal("no From of alice's home")
	}
	if got := linkSuggestion(home, "~/alice/home/Notez", all, byBase); got != " (maybe [[notes]]?)" {
		t.Errorf("suggestion %q; want notes in alice's home", got)
	}
}

// missingLinks, through Access.CanSee: a link into another user's private
// folder is never reported, whether or not the page is there; its owner
// is told of the missing one alone.
func TestMissingLinksLeaveAnotherUsersPagesOut(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n", "~/bob/home/diary": "# Diary\n"})
	wikitest.WithGroups(t, wk, nil, "alice", "bob")
	text := "[[/~/bob/home/diary]] [[/~/bob/home/plans]] [d](/page/~/bob/home/diary) [p](/page/~/bob/home/plans) [[Nowhere]]\n"
	missing := func(who string) map[string]string {
		return toolsFor(wk).missingLinks(text, toolsFor(wk).linkPages(access.AsUser(who)), "main/notes/x", access.AsUser(who))
	}
	if got, want := missing("alice"), map[string]string{"[[Nowhere]]": "main/nowhere"}; !reflect.DeepEqual(got, want) {
		t.Errorf("alice: %v; want %v", got, want)
	}
	want := map[string]string{"[[Nowhere]]": "main/nowhere", "[[/~/bob/home/plans]]": "~/bob/home/plans",
		"[p](/page/~/bob/home/plans)": "~/bob/home/plans"}
	if got := missing("bob"); !reflect.DeepEqual(got, want) {
		t.Errorf("bob: %v; want %v", got, want)
	}
}

// closeInContent leaves out the pages a new text links to, resolved from
// its page (Pages.LinksFrom): a link to golf, relative from a folder,
// keeps golf from the pages it names as close.
func TestCloseInContentLeavesItsLinksOut(t *testing.T) {
	wk := wikitest.New(t, maps.Clone(wikitest.SemanticPages))
	wikitest.WithGroups(t, wk, nil, "alice")
	x := wikitest.SemanticIndex(t, wk)
	x.Sync()
	wk.Search.Semantic = x
	t.Cleanup(func() { wk.Search.Semantic = nil })
	tl := toolsFor(wk)
	text := "# Car\n\nBremsen beim Mechaniker, Werkstatt.\n"
	if got := tl.closeInContent("main/cars/new", text, map[string]bool{}, access.AsUser("alice")); !strings.Contains(got, "golf") {
		t.Fatalf("without a link golf should be close: %q", got)
	}
	if got := tl.closeInContent("main/cars/new", text+"[g](../golf.md)\n", map[string]bool{}, access.AsUser("alice")); strings.Contains(got, "golf") {
		t.Errorf("a page linked to is named as close: %q", got)
	}
}
