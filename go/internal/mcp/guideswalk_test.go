package mcp

import (
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/wiki/wikitest"
)

// The guides a write asks for a page of any space start with the wiki's
// guide, on either layout: wiki-guide in one repository, main/wiki-guide
// with a repository per space (format 4), where the main space's folder
// is on no other page's way; then the folders from the page's space down,
// a space's guide only to who sees that space.
func TestGuidesWalkAsksTheWikisGuideOfEverySpace(t *testing.T) {
	for _, spaced := range []bool{false, true} {
		guide, dev, own := "wiki-guide", "spaces/dev", "spaces/~/alice"
		if spaced {
			guide, dev, own = "main/wiki-guide", "dev", "~/alice/home"
		}
		wk := wikitest.New(t, map[string]string{
			guide: "# Guide\n\nRule W.\n", dev + "/AGENTS": "# Dev\n\nRule D.\n", dev + "/plan": "# Plan\n",
			own + "/pantry": "# Pantry\n", own + "/AGENTS": "# Own\n\nRule A.\n",
		})
		if spaced {
			wikitest.OnSpaceStores(t, wk, "main", "dev", "~/alice/home", "~/bob/home")
		}
		wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
		for _, c := range []struct {
			who, page string
			want      []string
		}{
			{"alice", own + "/pantry", []string{guide, own + "/AGENTS"}},
			{"alice", dev + "/plan", []string{guide, dev + "/AGENTS"}},
			{"bob", dev + "/new", []string{guide}}, // dev's guide not to who isn't in dev
		} {
			found, err := toolsFor(wk).guidesFor(c.page, access.AsUser(c.who))
			var got []string
			for _, g := range found {
				got = append(got, g.slug)
			}
			if err != nil || !slices.Equal(got, c.want) {
				t.Errorf("spaced %v, %s's guides for %s: %v %v, want %v", spaced, c.who, c.page, got, err, c.want)
			}
		}
	}
}
