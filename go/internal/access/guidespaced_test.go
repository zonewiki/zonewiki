package access

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

// guideSpacedUnread: the wiki's guide's reading of ac made to fail under
// the layout (main its folder's prefix): wiki-guide pulls in
// notes/loop.md, a link to itself no read gets past (unreadGuideLoop),
// and the reading is forgotten by the guide's own file
// (ForgetGuideReadings), so it is read anew failed.
func guideSpacedUnread(t *testing.T, ac *Access, main, guide string) {
	t.Helper()
	guideFile := filepath.Join(ac.WikiRoot(), filepath.FromSlash(main+"wiki-guide.md"))
	mustDo(t, os.WriteFile(guideFile, []byte(guide+"@notes/loop.md\n"), 0o666))
	unreadGuideLoop(t, ac, main+"notes/loop.md")
	ac.GuidePulls.Lock()
	ac.GuidePulls.at = time.Now() // so only ForgetGuideReadings reads it anew
	ac.GuidePulls.Unlock()
	ac.ForgetGuideReadings([]string{guideFile})
	if !ac.WikiGuideReading().unreadAny() {
		t.Fatal("the guide's reading didn't fail")
	}
}

// Where the wiki's guide's reading failed, a page of the main space's
// folder is written only by who writes the guide, under each layout
// (main/x under SpaceStores): alice, a main writer who is no admin, is
// refused main's pages, also one named past a folder of Zonewiki's own
// and back (notes/_x/.., the page notes under OneStore), and still writes
// dev's page and her own.
func TestGuideSpacedUnreadGuardsMainsPages(t *testing.T) {
	t.Parallel()
	for _, c := range guideSpacedLayouts {
		t.Run(c.name, func(t *testing.T) {
			ac := guideSpacedAccess(t, c.layout, c.main, c.out, c.guide)
			alice, own := AsUser("alice"), "spaces/~/alice/p"
			if c.layout == place.SpaceStores {
				own = "~/alice/home/p"
			}
			if ac.GuideRefused(alice, c.main+"notes/other") {
				t.Fatal("a page no guide pulls in is guarded before the reading fails")
			}
			guideSpacedUnread(t, ac, c.main, c.guide)
			guarded := []string{c.main + "notes/other", c.main + "x"}
			if c.layout == place.OneStore {
				guarded = append(guarded, "notes/_x/..", "notes/x/_y/..", "_tasks/..")
			}
			for _, slug := range guarded {
				if ac.CanWrite(alice, slug) {
					t.Errorf("alice writes %s while the guide can't be read", slug)
				}
			}
			for _, slug := range []string{c.out, own} {
				if !ac.CanWrite(alice, slug) {
					t.Errorf("alice doesn't write %s, outside the main space's folder", slug)
				}
			}
			if !ac.CanWrite(AsUser("dana"), c.main+"notes/other") {
				t.Errorf("dana, an admin, doesn't write %snotes/other", c.main)
			}
		})
	}
}

// What a write would make the wiki's guide pull in is asked under each
// layout: with the main space narrowed to alice, dana (an admin outside
// it) is refused a line pulling notes/secret into the guide's own file,
// into a page it pulls in, and into a new Claude.md at the main folder's
// top; the guide written as it is passes.
func TestGuideSpacedPullsRefusedAsksTheMainFolder(t *testing.T) {
	t.Parallel()
	for _, c := range guideSpacedLayouts {
		t.Run(c.name, func(t *testing.T) {
			ac := guideSpacedAccess(t, c.layout, c.main, c.out, c.guide)
			writeSpace(t, ac, place.MainSpaceFile, "members = alice:owns\n")
			dana, root := AsUser("dana"), ac.WikiRoot()
			file := func(name string) string { return filepath.Join(root, filepath.FromSlash(c.main+name)) }
			same := c.guide
			if err := ac.GuidePullsRefused(dana, map[string]*string{file("wiki-guide.md"): &same}); err != nil {
				t.Fatalf("the guide written as it is: %v", err)
			}
			line := "# Guide\n\n@notes/secret.md\n"
			for _, name := range []string{"wiki-guide.md", "notes/style.md", "Claude.md"} {
				err := ac.GuidePullsRefused(dana, map[string]*string{file(name): &line})
				if err == nil || !strings.Contains(err.Error(), "secret") {
					t.Errorf("dana pulls notes/secret in through %s%s: %v", c.main, name, err)
				}
			}
		})
	}
}

// Under a layout that is neither, a write of any file by a guide's name at
// a folder's top forgets the guide's reading and is asked as the guide's
// (refused to who writes outside the main space: its reading is unread),
// never passed as no guide's file.
func TestGuideSpacedNoLayoutForgetsAndRefuses(t *testing.T) {
	t.Parallel()
	ac := guideSpacedAccess(t, place.OneStore, "", "spaces/dev/x", guideSpacedLayouts[0].guide)
	ac.SplitStores(place.StoreLayout(99), nil)
	file := filepath.Join(ac.WikiRoot(), "elsewhere", "wiki-guide.md")
	ac.GuidePulls.Lock()
	ac.GuidePulls.Slugs = map[string]bool{}
	ac.GuidePulls.Unlock()
	ac.ForgetGuideReadings([]string{file})
	ac.GuidePulls.Lock()
	forgot := ac.GuidePulls.Slugs == nil
	ac.GuidePulls.Unlock()
	if !forgot {
		t.Error("a guide's file under no layout leaves the reading kept")
	}
	writeSpace(t, ac, place.MainSpaceFile, "members = alice:owns\n") // dana, an admin, writes in no main space
	text := "# Guide\n"
	if ac.GuidePullsRefused(AsUser("dana"), map[string]*string{file: &text}) == nil {
		t.Error("a guide's file under no layout is written past an unread reading")
	}
}

// Under SpaceStores, where the wiki's guide's reading failed, writesUnread
// itself refuses alice (a main writer who is no admin) every spelling of
// a main page no store holds as spelled (unclean, another case, no one's)
// and any page under a layout that is neither, not only because PlaceOf
// reads it as no one's (asked with the place main's, as a PlaceOf that
// folded would answer); dev's page and her own stay hers to write.
func TestGuideSpacedUnreadRefusesUncleanSpellings(t *testing.T) {
	t.Parallel()
	c := guideSpacedLayouts[1]
	ac := guideSpacedAccess(t, c.layout, c.main, c.out, c.guide)
	guideSpacedUnread(t, ac, c.main, c.guide)
	alice := AsUser("alice")
	for _, slug := range []string{"main/a/../notes", "main//notes", "/main/notes", "main/./notes", "Main/notes", "MAIN/notes",
		"dev/../main/notes", "~/Alice/home/../../main/notes"} {
		if ac.writesUnread(slug, place.Everyone(), alice) {
			t.Errorf("%s: written while the guide can't be read", slug)
		}
		if ac.writesUnread(slug, ac.PlaceOf(slug), alice) {
			t.Errorf("%s at its PlaceOf (%v): written while the guide can't be read", slug, ac.PlaceOf(slug))
		}
	}
	for _, slug := range []string{"dev/x", "~/alice/home/p"} {
		if !ac.writesUnread(slug, ac.PlaceOf(slug), alice) {
			t.Errorf("%s: refused, outside the main space's folder", slug)
		}
	}
	ac.SplitStores(place.StoreLayout(99), nil)
	if ac.writesUnread("dev/x", ac.PlaceOf("dev/x"), alice) {
		t.Error("dev/x written under a layout that is neither, the guide's reading unread")
	}
}
