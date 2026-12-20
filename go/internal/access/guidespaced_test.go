package access

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// guideSpacedLayouts: the wiki's guide's tree under each layout: the main
// space's folder (the top, or main), the page outside it a pull climbing
// out reaches (spaces/dev/x, dev/x), and the guide's text, whose lines
// pull in notes/style, try one past the folder (out), one climbing out
// and back (../main/notes/back under SpaceStores), and one in a folder of
// Zonewiki's own (_tasks/x).
var guideSpacedLayouts = []struct {
	name   string
	layout place.StoreLayout
	main   string // the main space's folder's rel prefix
	out    string // a page of dev, outside the main space's folder
	guide  string // wiki-guide's text
}{
	{"OneStore", place.OneStore, "", "spaces/dev/x",
		"# Guide\n\n@notes/style.md\n@spaces/dev/x.md\n@_tasks/x.md\n"},
	{"SpaceStores", place.SpaceStores, "main/", "dev/x",
		"# Guide\n\n@notes/style.md\n@../dev/x.md\n@../main/notes/back.md\n@_tasks/x.md\n"},
}

// guideSpacedAccess: spacesWiki (alice in dev, a main writer who is no
// admin; dana an admin) with the wiki's guide's tree written under the
// layout (guideSpacedLayouts' row), the stores split under SpaceStores
// (main, dev, ~/alice/home, as placeSpacedAccess). Skipped where the wiki
// is kept in another store (one store whole).
func guideSpacedAccess(t *testing.T, layout place.StoreLayout, main, out, guide string) *Access {
	t.Helper()
	if store.OpenerInUse() != nil {
		t.Skip("the wiki kept in another store")
	}
	ac := spacesWiki(t)
	for rel, text := range map[string]string{
		main + "wiki-guide.md": guide, main + "AGENTS.md": "# Top\n", main + "notes/style.md": "# Style\n",
		main + "notes/back.md": "# Back\n", main + "notes/other.md": "# Other\n", main + "notes/AGENTS.md": "# Notes\n",
		main + "_tasks/x.md": "# Tasks\n", out + ".md": "# Dev\n",
	} {
		p := filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel))
		mustDo(t, os.MkdirAll(filepath.Dir(p), 0o777))
		mustDo(t, os.WriteFile(p, []byte(text), 0o666))
	}
	if layout == place.SpaceStores {
		mustDo(t, os.MkdirAll(filepath.Join(ac.Cfg.Data, "~", "alice", "home"), 0o777)) // each store's folder there
		ac.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev", "~/alice/home"})
	}
	ac.GuidePulls.Lock()
	ac.GuidePulls.Slugs = nil // read anew under this layout
	ac.GuidePulls.Unlock()
	return ac
}

// A page the wiki's guide pulls in from the main space's folder is the
// guide's under each layout (main/notes/style under SpaceStores, as
// PlaceOf reads it), and a main writer who is no admin (alice) is refused
// it while she writes the page beside it; dana, an admin, writes it.
func TestGuideSpacedPullIsTheGuides(t *testing.T) {
	t.Parallel()
	for _, c := range guideSpacedLayouts {
		t.Run(c.name, func(t *testing.T) {
			ac := guideSpacedAccess(t, c.layout, c.main, c.out, c.guide)
			style, other := c.main+"notes/style", c.main+"notes/other"
			if !ac.WikiGuidePulls()[style] || !ac.PlaceOf(style).WikiGuide() || !ac.GuidePage(style) {
				t.Fatalf("%s isn't the guide's: pulls %v, place %+v", style, ac.WikiGuidePulls(), ac.PlaceOf(style))
			}
			if !ac.PlaceOf(c.main + "wiki-guide").WikiGuide() {
				t.Errorf("%swiki-guide isn't the guide's", c.main)
			}
			alice, dana := AsUser("alice"), AsUser("dana")
			if !ac.CanWrite(alice, other) {
				t.Fatalf("alice doesn't write %s: no main writer", other)
			}
			if ac.CanWrite(alice, style) || !ac.GuideRefused(alice, style) {
				t.Errorf("alice, no admin, writes %s, which the guide pulls in", style)
			}
			if !ac.CanWrite(dana, style) {
				t.Errorf("dana, an admin, doesn't write %s", style)
			}
		})
	}
}

// A pull leaving the main space's folder is none under each layout: one
// into dev's folder, one climbing out of main and back into it, one into
// a folder of Zonewiki's own; the reading's own check (Pulls) says so of
// the file outside too, and the page stays its own place's.
func TestGuideSpacedPullOutOfMainIsNone(t *testing.T) {
	t.Parallel()
	for _, c := range guideSpacedLayouts {
		t.Run(c.name, func(t *testing.T) {
			ac := guideSpacedAccess(t, c.layout, c.main, c.out, c.guide)
			pulls := ac.WikiGuidePulls()
			for _, slug := range []string{c.out, c.main + "notes/back", c.main + "_tasks/x"} {
				if pulls[slug] || ac.PlaceOf(slug).WikiGuide() {
					t.Errorf("%s is pulled in: %v", slug, pulls)
				}
			}
			if got := ac.PlaceOf(c.out); got != SpacePlace("dev") {
				t.Errorf("PlaceOf(%s) = %+v, want dev's", c.out, got)
			}
			root := ac.WikiRoot()
			guide := filepath.Join(root, filepath.FromSlash(c.main+"wiki-guide.md"))
			if ac.WikiGuideReading().Pulls(guide, filepath.Join(root, filepath.FromSlash(c.out+".md"))) {
				t.Errorf("the reading pulls in %s", c.out)
			}
		})
	}
}

// The AGENTS.md at the top of the main space's folder (main/AGENTS under
// SpaceStores) is the wiki's guide's, no space's guide: the spaces'
// guides' reading doesn't start from it; it does from notes/AGENTS.md in
// the main space's folder, a space's guide as before the layouts.
func TestGuideSpacedMainAgentsIsNoSpacesGuide(t *testing.T) {
	t.Parallel()
	for _, c := range guideSpacedLayouts {
		t.Run(c.name, func(t *testing.T) {
			ac := guideSpacedAccess(t, c.layout, c.main, c.out, c.guide)
			root := ac.WikiRoot()
			r := ac.spaceGuidesReading()
			if top := filepath.Join(root, filepath.FromSlash(c.main+"AGENTS.md")); r.starts[top] {
				t.Errorf("%sAGENTS is a space's guide", c.main)
			}
			if notes := filepath.Join(root, filepath.FromSlash(c.main+"notes/AGENTS.md")); !r.starts[notes] {
				t.Errorf("%snotes/AGENTS isn't a space's guide: %v", c.main, r.starts)
			}
			if !ac.PlaceOf(c.main + "AGENTS").WikiGuide() {
				t.Errorf("%sAGENTS isn't the wiki's guide's", c.main)
			}
		})
	}
}

// Under a layout that is neither the wiki's guide has no folder: its
// reading is unread (so a write it could be about is refused), never an
// empty one that pulls nothing and lets every write through.
func TestGuideSpacedNoLayoutReadsUnread(t *testing.T) {
	t.Parallel()
	ac := guideSpacedAccess(t, place.OneStore, "", "spaces/dev/x", guideSpacedLayouts[0].guide)
	ac.SplitStores(place.StoreLayout(99), nil)
	r := ac.wikiGuideReading(nil)
	if !r.unreadAny() || r.Pulls("a", "b") {
		t.Errorf("a reading under no layout: unread %v", r.unreadAny())
	}
	if guidePullable(place.StoreLayout(99), "notes/style.md") || guideAtTop(place.StoreLayout(99), "wiki-guide") {
		t.Error("a layout that is neither has a guide's folder")
	}
}
