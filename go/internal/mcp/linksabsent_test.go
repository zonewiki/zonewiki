package mcp

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/wiki/wikitest"
)

// Through read_page and check_links, on a wiki of each layout (design-6b,
// 6b5): a link to a page the reader can't see reads as one that doesn't
// exist either way, never as broken, whether or not the page is there, so
// neither tool tells bob what dev holds; alice, in dev, is told of the
// missing dev page alone. Under SpaceStores a bare link is its space's:
// main's [[gone]] is main/gone.
func TestLinksAbsentEitherWay(t *testing.T) {
	for _, l := range []place.StoreLayout{place.OneStore, place.SpaceStores} {
		dev, page := "/spaces/dev/", "notes"
		if l == place.SpaceStores {
			dev, page = "/dev/", "main/notes"
		}
		wk := wikitest.New(t, map[string]string{page: "# Notes\n\n[[" + dev + "b]] [[" + dev + "none]] [[gone]]\n",
			strings.TrimPrefix(dev, "/") + "b": "# B\n"})
		if l == place.SpaceStores {
			wikitest.OnSpaceStores(t, wk, "main", "dev")
		}
		wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
		tl := toolsFor(wk)
		for user, want := range map[string]string{"alice": "[[" + dev + "none]], [[gone]]", "bob": "[[gone]]"} {
			got, err := tl.readPage(storeReadsArgs("slug", page), "", access.AsUser(user))
			if _, broken, _ := strings.Cut(got, "Broken links (no such page): "); err != nil || !strings.HasPrefix(broken, want+"\n") && broken != want {
				t.Errorf("%v: read_page as %s: %v, broken %q, want %q", l, user, err, broken, want)
			}
			got, err = tl.checkLinks(storeReadsArgs(), "", access.AsUser(user))
			if err != nil || strings.Contains(got, ": [["+dev+"b]]") || strings.Contains(got, "dev") != (user == "alice") ||
				strings.Contains(got, dev+"none]]") != (user == "alice") || !strings.Contains(got, "[[gone]]") {
				t.Errorf("%v: check_links as %s: %v %q", l, user, err, got)
			}
		}
	}
}
