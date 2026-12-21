package pages

import (
	"context"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// R7f: the pages' folder questions under SpaceStores, the OneStore
// answers unchanged beside them.

func TestSpacedCallersGuideKind(t *testing.T) {
	for _, c := range []struct {
		l            place.StoreLayout
		folder, slug string
		want         int
	}{
		{place.OneStore, "", "wiki-guide", 1},
		{place.OneStore, "main", "main/wiki-guide", 0},
		{place.SpaceStores, "main", "main/wiki-guide", 1},
		{place.SpaceStores, "", "wiki-guide", 0}, // the top is no space's: no guide there
		{place.SpaceStores, "dev", "dev/wiki-guide", 0},
		{place.SpaceStores, "dev", "dev/AGENTS", 2},
	} {
		if got := guideKind(c.l, c.folder, c.slug); got != c.want {
			t.Errorf("guideKind(%v, %q, %q) = %d, want %d", c.l, c.folder, c.slug, got, c.want)
		}
	}
}

func TestSpacedCallersDeletedPageName(t *testing.T) {
	for _, c := range []struct {
		slug       string
		one, split bool
	}{
		{"spaces/~/alice/x", true, false},
		{"~/alice/home/x", false, true},
		{"main/x", true, true},
		{"main/~x", false, false},
	} {
		if got := deletedPageName(place.OneStore, c.slug); got != c.one {
			t.Errorf("OneStore: deletedPageName(%q) = %v, want %v", c.slug, got, c.one)
		}
		if got := deletedPageName(place.SpaceStores, c.slug); got != c.split {
			t.Errorf("SpaceStores: deletedPageName(%q) = %v, want %v", c.slug, got, c.split)
		}
	}
}

func TestSpacedCallersTakesUploads(t *testing.T) {
	dev, task := place.Place{Kind: place.OfSpace, Name: "dev"}, place.PlaceOfTask("t1")
	if !takesUploads(place.SpaceStores, place.Everyone(), dev) {
		t.Error("SpaceStores: a page from main to dev takes no uploads")
	}
	if takesUploads(place.SpaceStores, task, dev) || !takesUploads(place.OneStore, task, dev) {
		t.Error("a task's place keeps uploads under SpaceStores, or none under OneStore")
	}
}

// spacedCallersPages: a test wiki of pages (testPages), split on
// SpaceStores into the stores keys (each holding a page in pages).
// Skipped where the wiki is kept in another store (one store whole).
func spacedCallersPages(t *testing.T, pages map[string]string, keys ...storage.StoreKey) *Pages {
	t.Helper()
	if store.OpenerInUse() != nil {
		t.Skip("the wiki kept in another store")
	}
	pg := testPages(t, pages)
	pg.SplitStores(place.SpaceStores, keys)
	return pg
}

// The guides of the main space's folder are main/wiki-guide first, then
// its guide files, under SpaceStores; dev's are its own; the top, no
// space's, has no wiki's guide. Under OneStore the top's are unchanged.
func TestSpacedCallersGuidesIn(t *testing.T) {
	one := testPages(t, map[string]string{"wiki-guide": "# G\n", "AGENTS": "# A\n", "spaces/dev/AGENTS": "# D\n"})
	if got, err := one.GuidesIn(""); err != nil || !slices.Equal(got, []string{"wiki-guide", "AGENTS"}) {
		t.Errorf("OneStore: the top's guides %v, %v", got, err)
	}
	pg := spacedCallersPages(t, map[string]string{"main/wiki-guide": "# G\n", "main/AGENTS": "# A\n", "dev/AGENTS": "# D\n"}, "main", "dev")
	for _, c := range []struct {
		folder string
		want   []string
	}{
		{"main", []string{"main/wiki-guide", "main/AGENTS"}},
		{"dev", []string{"dev/AGENTS"}},
	} {
		if got, err := pg.GuidesIn(c.folder); err != nil || !slices.Equal(got, c.want) {
			t.Errorf("SpaceStores: %s's guides %v, %v; want %v", c.folder, got, err, c.want)
		}
	}
	if got, _ := pg.GuidesIn(""); slices.Contains(got, "wiki-guide") || slices.Contains(got, "main/wiki-guide") {
		t.Errorf("SpaceStores: the top's guides %v name the wiki's guide", got)
	}
}

// A link to a missing shared page on a page of dev makes it in dev's
// folder at its name in the main folder: "idea" in spaces/dev under
// OneStore, main/idea as dev/idea under SpaceStores.
func TestSpacedCallersLinkNewTarget(t *testing.T) {
	alice := access.AsUser("alice")
	one := spacesWiki(t)
	putFile(t, one, "spaces/dev/notes.md", []byte("# Notes\n"))
	if target, group, err := one.LinkNewTarget(alice, "spaces/dev/notes", "idea"); err != nil || target != "spaces/dev/idea" || group != "dev" {
		t.Errorf("OneStore: %q for %q, %v", target, group, err)
	}
	if store.OpenerInUse() != nil {
		t.Skip("the wiki kept in another store")
	}
	pg := spacesWiki(t)
	for _, rel := range []string{"main/x.md", "dev/notes.md", "~/alice/home/index.md"} {
		putFile(t, pg, rel, []byte("# Page\n"))
	}
	pg.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev", "~/alice/home"})
	if target, group, err := pg.LinkNewTarget(alice, "dev/notes", "main/idea"); err != nil || target != "dev/idea" || group != "dev" {
		t.Errorf("SpaceStores: %q for %q, %v", target, group, err)
	}
	if target, _, err := pg.LinkNewTarget(alice, "dev/notes", "idea"); err == nil {
		t.Errorf("SpaceStores: the top's idea, no one's, offered %q", target)
	}
}

// spacedCallersFoldersPages: recipes in main, a roadmap in dev, alice's
// diary and bob's plan in their personal spaces, under SpaceStores
// (stores main, dev, ~/alice/home, ~/bob/home); alice and bob users.
func spacedCallersFoldersPages(t *testing.T) *Pages {
	t.Helper()
	pg := spacedCallersPages(t, map[string]string{
		"main/recipes/bread": "# Bread\n", "main/recipes/cakes/sponge": "# Sponge\n",
		"dev/roadmap": "# Roadmap\n", "~/alice/home/diary": "# Diary\n", "~/bob/home/plan": "# Plan\n",
	}, "main", "dev", "~/alice/home", "~/bob/home")
	withUsers(t, pg, "alice", "bob")
	return pg
}

// The users' folders holding a page are their personal spaces' under
// each layout: spaces/~/alice, ~/alice/home.
func TestSpacedCallersUserFoldersHeld(t *testing.T) {
	one := testPages(t, map[string]string{"recipes/bread": "# Bread\n", "spaces/~/alice/diary": "# Diary\n"})
	if held, err := one.UserFoldersHeld(context.Background()); err != nil || !maps.Equal(held, map[string]bool{"spaces/~/alice": true}) {
		t.Errorf("OneStore: %v, %v", held, err)
	}
	pg := spacedCallersFoldersPages(t)
	if held, err := pg.UserFoldersHeld(context.Background()); err != nil || !maps.Equal(held, map[string]bool{"~/alice/home": true, "~/bob/home": true}) {
		t.Errorf("SpaceStores: %v, %v", held, err)
	}
}

// A folder lists its own place's pages under SpaceStores and finds its
// nearest folder holding one; a name in another case, an unclean one or a
// folder of no store lists nothing, and bob's personal space nothing for
// alice.
func TestSpacedCallersFolderListing(t *testing.T) {
	pg := spacedCallersFoldersPages(t)
	alice := &shared.Req{User: access.AsUser("alice")}
	l, ok := pg.ListFolder(alice, "main/recipes", pagefiles.FolderAsk{})
	if !ok || !slices.Equal(pastContentSlugsOf(l), []string{"main/recipes/bread"}) || len(l.Folders) != 1 || l.Folders[0].Name != "cakes" {
		t.Errorf("main/recipes: %v %v %+v", ok, pastContentSlugsOf(l), l.Folders)
	}
	if l, ok := pg.ListFolder(alice, "~/alice/home", pagefiles.FolderAsk{}); !ok || !slices.Equal(pastContentSlugsOf(l), []string{"~/alice/home/diary"}) {
		t.Errorf("alice's home: %v %v", ok, pastContentSlugsOf(l))
	}
	for _, folder := range []string{"Main/recipes", "main//recipes", "dev/../main/recipes", "~/alice", "~/Alice/home", "~/bob/home"} {
		if l, _ := pg.ListFolder(alice, folder, pagefiles.FolderAsk{}); len(l.Pages)+len(l.Folders) > 0 {
			t.Errorf("%s lists %v %+v", folder, pastContentSlugsOf(l), l.Folders)
		}
	}
	if found, ok := pg.FoundFolder(alice, "main/recipes/gone/x"); !ok || found != "main/recipes" {
		t.Errorf("FoundFolder(main/recipes/gone/x) = %q, %v", found, ok)
	}
}

// The folders offered for filing a note are alice's personal space's
// (her own) and main's (the wiki's), never bob's, nor ~ and ~/alice,
// which are no store's.
func TestSpacedCallersFolderChoices(t *testing.T) {
	pg := spacedCallersFoldersPages(t)
	var got []string
	for _, c := range pg.FolderChoices(&shared.Req{User: access.AsUser("alice")}) {
		got = append(got, c.Path)
	}
	for _, want := range []string{"~/alice/home", "main/recipes", "main/recipes/cakes"} {
		if !slices.Contains(got, want) {
			t.Errorf("%s not offered: %v", want, got)
		}
	}
	for _, never := range []string{"~", "~/alice", "~/bob", "~/bob/home", "dev"} {
		if slices.Contains(got, never) {
			t.Errorf("%s offered: %v", never, got)
		}
	}
}

// An import goes into a new folder inside alice's personal space, its
// home that space's; the space's own folder, another case and a folder
// of no store are refused.
func TestSpacedCallersImportInto(t *testing.T) {
	pg := spacedCallersFoldersPages(t)
	alice := access.AsUser("alice")
	to, err := pg.checkImportFolder(alice, "~/alice/home/vault")
	if err != nil || to.folder != "~/alice/home/vault" || to.home != "~/alice/home/index" {
		t.Errorf("into ~/alice/home/vault: %+v, %v", to, err)
	}
	for _, folder := range []string{"~/alice/home", "~/Alice/home/vault", "~/alice/vault", "~/bob/home/vault", "main/../~/alice/home/vault"} {
		if to, err := pg.checkImportFolder(alice, folder); err == nil {
			t.Errorf("into %s: %+v", folder, to)
		}
	}
}

// A start takes away the temp files cut-off uploads left in the uploads'
// folders of the layout: dev/_assets and ~/alice/home/_assets under
// SpaceStores (each store with its repository, which says what it
// tracks: only with git, in a wiki on disk), spaces/dev/_assets under
// OneStore.
func TestSpacedCallersSweepAtStartGlobs(t *testing.T) {
	one := testPages(t, map[string]string{"spaces/dev/roadmap": "# Roadmap\n"})
	type sweep struct {
		name  string
		pg    *Pages
		temps []string
	}
	cases := []sweep{{"OneStore", one, []string{"spaces/dev/_assets/.a.png.tmp-1"}}}
	if _, err := exec.LookPath("git"); err == nil && store.OpenerInUse() == nil {
		pg := spacedCallersFoldersPages(t)
		pg.Cfg.Caps.History = true
		if err := pg.GitSetup(); err != nil {
			t.Fatal(err)
		}
		cases = append(cases, sweep{"SpaceStores", pg, []string{"dev/_assets/.a.png.tmp-1", "~/alice/home/_assets/.b.png.tmp-2"}})
	}
	for _, c := range cases {
		for _, rel := range c.temps {
			abs := filepath.Join(c.pg.Cfg.Data, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(abs), 0o777); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(abs, []byte("half"), 0o666); err != nil {
				t.Fatal(err)
			}
			cutTempsOld(t, c.pg, rel)
		}
		c.pg.SweepAtStart(time.Now().Add(-time.Hour))
		for _, rel := range c.temps {
			if pagefiles.Exists(filepath.Join(c.pg.Cfg.Data, filepath.FromSlash(rel))) {
				t.Errorf("%s: %s left after a start", c.name, rel)
			}
		}
	}
}

// What lies uncommitted in a group's folder the writer isn't in, or in
// another user's personal space, is committed first under SpaceStores
// too, in that space's store, under the folder's name.
func TestSpacedCallersOthersFilesSavedUnderTheirFolder(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	if store.OpenerInUse() != nil {
		t.Skip("the wiki kept in another store")
	}
	for _, c := range []struct{ key, files, want string }{
		{"dev", "dev/a.md dev/b.md", "Save 2 files in dev"},
		{"~/alice/home", "~/alice/home/a.md ~/alice/home/notes/b.md", "Save 2 files in ~/alice/home"},
	} {
		cn, _ := configContent(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\ngroups = dev\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
		ph := sharedtest.HoldPages(t, cn)
		cn.Cfg.Caps.History = true
		writeTestPage(t, cn, "main/index.md")
		writeTestPage(t, cn, path.Join(c.key, "index.md"))
		cn.SplitStores(place.SpaceStores, []storage.StoreKey{"main", storage.StoreKey(c.key)})
		if err := cn.GitSetup(); err != nil { // each store's repository, holding its first commit
			t.Fatal(err)
		}
		for _, rel := range strings.Fields(c.files) {
			writeTestPage(t, cn, rel)
		}
		if err := cn.CommitOthersDrafts(ph, access.AsUser("bob"), nil); err != nil {
			t.Fatal(err)
		}
		repo := filepath.Join(cn.Cfg.Data, filepath.FromSlash(c.key))
		out, _ := exec.Command("git", "-C", repo, "log", "-1", "--format=%s").Output()
		if got := strings.TrimSpace(string(out)); got != c.want {
			t.Errorf("the commit of %s: %q, want %q", c.files, got, c.want)
		}
	}
}

// A note's day is read from its slug as the wiki's layout files notes:
// at the top of ~/alice/home under SpaceStores, of spaces/~/alice under
// OneStore; a slug of the other layout, in another case or below a
// folder is no note's.
func TestSpacedCallersNoteDate(t *testing.T) {
	const stamp = "2026-10-27_09-30-00_idea"
	one := testPages(t, map[string]string{"index": "# Home\n"})
	pg := spacedCallersPages(t, map[string]string{"main/index": "# Home\n"}, "main")
	for _, c := range []struct {
		pg        *Pages
		slug, day string
	}{
		{one, "spaces/~/alice/" + stamp, "2026-10-27"},
		{one, "~/alice/home/" + stamp, ""},
		{pg, "~/alice/home/" + stamp, "2026-10-27"},
		{pg, "spaces/~/alice/" + stamp, ""},
		{pg, stamp, ""},
		{pg, "~/Alice/home/" + stamp, ""},
		{pg, "~/alice/home/notes/" + stamp, ""},
		{pg, "~/alice/journal/" + stamp, ""},
	} {
		if got := c.pg.NoteDate(c.slug); got != c.day {
			t.Errorf("%v: NoteDate(%q) = %q, want %q", c.pg.Layout() == place.SpaceStores, c.slug, got, c.day)
		}
	}
	if got := pg.AppendHeading("~/alice/home/"+stamp, "Idea"); got != "Idea (2026-10-27)" {
		t.Errorf("SpaceStores: AppendHeading %q", got)
	}
	if got := one.AppendHeading("spaces/~/alice/"+stamp, "Idea"); got != "Idea (2026-10-27)" {
		t.Errorf("OneStore: AppendHeading %q", got)
	}
}

// Others' drafts are looked for outside main's folder under SpaceStores
// (main's uncommitted files are no others'), in spaces/ under OneStore.
func TestSpacedCallersPlacesScope(t *testing.T) {
	for _, c := range []struct {
		l    place.StoreLayout
		rel  string
		want bool
	}{
		{place.SpaceStores, "main/draft.md", false},
		{place.SpaceStores, "main/notes/draft.md", false},
		{place.SpaceStores, "dev/draft.md", true},
		{place.SpaceStores, "~/alice/home/draft.md", true},
		{place.OneStore, "draft.md", false},
		{place.OneStore, "spaces/dev/draft.md", true},
	} {
		if got := placesScope(c.l).Covers(c.rel); got != c.want {
			t.Errorf("placesScope(%v) covers %q: %v, want %v", c.l, c.rel, got, c.want)
		}
	}
}

// Under SpaceStores no folder is spaces/: what is kept nowhere ("notes"
// at the top, "Dev/x", "~/alice", "spaces/x") is said without naming
// spaces/, the slug read as spelled. Under OneStore spaces/ is named, in
// any case, as before.
func TestSpacedCallersNoSpacesFolderWords(t *testing.T) {
	pg := spacedCallersPages(t, map[string]string{
		"main/index": "# Home\n", "dev/roadmap": "# Roadmap\n", "~/alice/home/diary": "# Diary\n",
	}, "main", "dev", "~/alice/home")
	withGroups(t, pg, nil, "alice:dev")
	for _, slug := range []string{"notes", "Dev/x", "~/alice", "main/a/../x", "spaces/x"} {
		why, ok := pg.NoOnesFolder(slug)
		if !ok || strings.Contains(why.String(), "spaces") {
			t.Errorf("NoOnesFolder(%q) = %q, %v; want no one's, spaces/ not named", slug, why.String(), ok)
		}
	}
	if got := pg.NotYoursFolder("dev/x").String(); got != "that folder is a space's you aren't in" {
		t.Errorf("NotYoursFolder(dev/x) = %q", got)
	}
	pg.SplitStores(place.OneStore, []storage.StoreKey{""})
	for _, slug := range []string{"spaces", "Spaces"} {
		if why, ok := pg.NoOnesFolder(slug); !ok || !strings.HasPrefix(why.String(), "spaces/ holds only") {
			t.Errorf("OneStore: NoOnesFolder(%q) = %q, %v", slug, why.String(), ok)
		}
	}
	if got := pg.NotYoursFolder("Spaces/Dev/../dev/x").String(); got != "that folder is a space's you aren't in" {
		t.Errorf("OneStore: NotYoursFolder = %q", got)
	}
}

// A note moved into a folder of alice's personal space under SpaceStores
// lands there, the space's key kept as written ("~/alice/home/notes"),
// as spaces/~/alice/notes does under OneStore (place.PromotedSlug).
func TestSpacedCallersMoveQuicknoteIntoAPrivateFolder(t *testing.T) {
	note := "~/alice/home/2026-01-02_10-00-00_idea"
	pg := spacedCallersPages(t, map[string]string{"main/x": "# X\n", note: "# Idea\n"}, "main", "~/alice/home")
	withUsers(t, pg, "alice")
	var moved string
	var err error
	pg.WithPagesLocked(func(ph shared.PagesHeld) {
		moved, _, err = pg.MoveQuicknote(ph, access.AsUser("alice"), note, "~/alice/home/Notes", "Idea", false, "", "")
	})
	if err != nil || moved != "~/alice/home/notes/idea" {
		t.Errorf("moved to %q, %v; want ~/alice/home/notes/idea", moved, err)
	}
}
