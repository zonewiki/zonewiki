package pages

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// R7f: the pages' folder questions in a store per space.

func TestSpacedCallersGuideKind(t *testing.T) {
	for _, c := range []struct {
		folder, slug string
		want         int
	}{
		{"main", "main/wiki-guide", 1},
		{"", "wiki-guide", 0}, // the top is no space's: no guide there
		{"dev", "dev/wiki-guide", 0},
		{"dev", "dev/AGENTS", 2},
	} {
		if got := guideKind(c.folder, c.slug); got != c.want {
			t.Errorf("guideKind(%q, %q) = %d, want %d", c.folder, c.slug, got, c.want)
		}
	}
}

func TestSpacedCallersDeletedPageName(t *testing.T) {
	for _, c := range []struct {
		slug string
		want bool
	}{
		{"spaces/~/alice/x", false},
		{"~/alice/home/x", true},
		{"main/x", true},
		{"main/~x", false},
	} {
		if got := deletedPageName(c.slug); got != c.want {
			t.Errorf("deletedPageName(%q) = %v, want %v", c.slug, got, c.want)
		}
	}
}

func TestSpacedCallersTakesUploads(t *testing.T) {
	dev, task := place.Place{Kind: place.OfSpace, Name: "dev"}, place.PlaceOfTask("t1", taskmodel.SharedOwner())
	if !takesUploads(place.Everyone(), dev) {
		t.Error("a store per space: a page from main to dev takes no uploads")
	}
	if takesUploads(task, dev) {
		t.Error("a task's place keeps uploads")
	}
	home, journal := place.Place{Kind: place.OfUser, Name: "alice"}, place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	if !takesUploads(home, journal) || !takesUploads(journal, home) || takesUploads(journal, journal) {
		t.Error("two private spaces of one user are two places, each one")
	}
	if guide := (place.Place{Kind: place.OfGuide}); takesUploads(place.Everyone(), guide) || takesUploads(guide, place.Everyone()) {
		t.Error("the wiki's guide has uploads apart from the main space's")
	}
}

// spacedCallersPages: a test wiki of pages (testPages), split where each space is a store
// into the stores keys (each holding a page in pages).
// Skipped where the wiki is kept in another store (one store whole).
func spacedCallersPages(t *testing.T, pages map[string]string, keys ...storage.StoreKey) *Pages {
	t.Helper()
	if storetest.KeptWhole() {
		t.Skip("the wiki kept in another store")
	}
	pg := testPages(t, pages)
	pg.SplitStores(keys)
	return pg
}

// The guides of the main space's folder are main/wiki-guide first, then
// its guide files, in a store per space; dev's are its own; the top, no
// space's, has no wiki's guide.
func TestSpacedCallersGuidesIn(t *testing.T) {
	pg := spacedCallersPages(t, map[string]string{"main/wiki-guide": "# G\n", "main/AGENTS": "# A\n", "dev/AGENTS": "# D\n"}, "main", "dev")
	for _, c := range []struct {
		folder string
		want   []string
	}{
		{"main", []string{"main/wiki-guide", "main/AGENTS"}},
		{"dev", []string{"dev/AGENTS"}},
	} {
		if got, err := pg.GuidesIn(c.folder); err != nil || !slices.Equal(got, c.want) {
			t.Errorf("a store per space: %s's guides %v, %v; want %v", c.folder, got, err, c.want)
		}
	}
	if got, _ := pg.GuidesIn(""); slices.Contains(got, "wiki-guide") || slices.Contains(got, "main/wiki-guide") {
		t.Errorf("a store per space: the top's guides %v name the wiki's guide", got)
	}
}

// spacedCallersFoldersPages: recipes in main, a roadmap in dev, alice's
// diary and bob's plan in their personal spaces, in a store per space
// (stores main, dev, ~/alice/home, ~/bob/home); alice and bob users.
func spacedCallersFoldersPages(t *testing.T) *Pages {
	t.Helper()
	pg := spacedCallersPages(t, map[string]string{
		"main/recipes/bread": "# Bread\n", "main/recipes/cakes/sponge": "# Sponge\n",
		"dev/roadmap": "# Roadmap\n", "~/alice/home/diary": "# Diary\n", "~/bob/home/plan": "# Plan\n",
	}, "main", "dev", "~/alice/home", "~/bob/home")
	accesstest.Users(t, pg.Access, "alice", "bob")
	return pg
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

// A note's day is read from its slug as the wiki's layout files notes:
// at the top of ~/alice/home; a slug of the earlier layout
// (spaces/~/alice), in another case or below a folder is no note's.
func TestSpacedCallersNoteDate(t *testing.T) {
	const stamp = "2026-10-27_09-30-00_idea"
	pg := spacedCallersPages(t, map[string]string{"main/index": "# Home\n"}, "main")
	for _, c := range []struct {
		pg        *Pages
		slug, day string
	}{
		{pg, "~/alice/home/" + stamp, "2026-10-27"},
		{pg, "spaces/~/alice/" + stamp, ""},
		{pg, stamp, ""},
		{pg, "~/Alice/home/" + stamp, ""},
		{pg, "~/alice/home/notes/" + stamp, ""},
		{pg, "~/alice/journal/" + stamp, ""},
	} {
		if got := c.pg.NoteDate(c.slug); got != c.day {
			t.Errorf("NoteDate(%q) = %q, want %q", c.slug, got, c.day)
		}
	}
	if got := pg.AppendHeading("~/alice/home/"+stamp, "Idea"); got != "Idea (2026-10-27)" {
		t.Errorf("a store per space: AppendHeading %q", got)
	}
}

// Others' drafts are looked for outside main's folder (main's uncommitted
// files are no others').
func TestSpacedCallersPlacesScope(t *testing.T) {
	for _, c := range []struct {
		rel  string
		want bool
	}{
		{"main/draft.md", false},
		{"main/notes/draft.md", false},
		{"dev/draft.md", true},
		{"~/alice/home/draft.md", true},
	} {
		if got := placesScope().Covers(c.rel); got != c.want {
			t.Errorf("placesScope covers %q: %v, want %v", c.rel, got, c.want)
		}
	}
}

// Where each space is a store, no folder is spaces/: what is kept nowhere ("notes"
// at the top, "Dev/x", "~/alice", "spaces/x") is said without naming
// spaces/, the slug read as spelled.
func TestSpacedCallersNoSpacesFolderWords(t *testing.T) {
	pg := spacedCallersPages(t, map[string]string{
		"main/index": "# Home\n", "dev/roadmap": "# Roadmap\n", "~/alice/home/diary": "# Diary\n",
	}, "main", "dev", "~/alice/home")
	accesstest.Groups(t, pg.Access, nil, "alice:dev")
	for _, slug := range []string{"notes", "Dev/x", "~/alice", "main/a/../x", "spaces/x"} {
		why, ok := pg.NoOnesFolder(slug)
		if !ok || strings.Contains(why.String(), "spaces") {
			t.Errorf("NoOnesFolder(%q) = %q, %v; want no one's, spaces/ not named", slug, why.String(), ok)
		}
	}
	if said := msgFolderMoveNotYours.With("dev/f").String(); strings.Contains(said, "spaces/") {
		t.Errorf("a folder's move names spaces/: %q", said)
	}
	for typed, users := range map[string]bool{"~alice/x": true, "~/Alice/x": true, "~/alice/home/!!!": false, "../x": false} {
		if err := NameUnusable(typed); strings.Contains(err.Error(), "~/alice/home/my-notes") != users {
			t.Errorf("%q: %v; where a user's pages are said: want %v", typed, err, users)
		}
	}
	if got := pg.NotYoursFolder("dev/x").String(); got != "that folder is in no space of yours" {
		t.Errorf("NotYoursFolder(dev/x) = %q", got)
	}
}

// A note moved into a folder of alice's personal space in a store per space
// lands there, the space's key kept as written ("~/alice/home/notes":
// place.PromotedSlug).
func TestSpacedCallersMoveQuicknoteIntoAPrivateFolder(t *testing.T) {
	note := "~/alice/home/2026-01-02_10-00-00_idea"
	pg := spacedCallersPages(t, map[string]string{"main/x": "# X\n", note: "# Idea\n"}, "main", "~/alice/home")
	accesstest.Users(t, pg.Access, "alice")
	var moved string
	var err error
	pg.WithPagesLocked(func(ph shared.PagesHeld) {
		moved, _, err = pg.MoveQuicknote(ph, access.AsUser("alice"), note, "~/alice/home/Notes", "Idea", false, "", "")
	})
	if err != nil || moved != "~/alice/home/notes/idea" {
		t.Errorf("moved to %q, %v; want ~/alice/home/notes/idea", moved, err)
	}
}

// A note moved with no folder named goes to the main space, asked first;
// while nobody is in that, into the user's private folder, unasked. A main
// space somebody else is in is still where it leads, refused as before, and
// so is one whose file is empty (a fault, not nobody).
func TestSpacedCallersMoveQuicknoteWithNoFolder(t *testing.T) {
	const note = "~/alice/home/2026-01-02_10-00-00_idea"
	for _, c := range []struct{ name, main, folder, moved string }{
		{"everyone in it", "members = everyone:writes, admins:owns\n", "main", ""},
		{"nobody in it", "members =\n", "~/alice/home", "~/alice/home/idea"},
		{"bob alone in it", "members = bob:owns\n", "main", ""},
		{"an empty file", "", "main", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			pg := spacedCallersPages(t, map[string]string{"main/x": "# X\n", note: "# Idea\n"}, "main", "~/alice/home")
			accesstest.Users(t, pg.Access, "alice", "bob")
			accesstest.WriteSpace(t, pg.Access, place.MainSpaceFile, c.main)
			alice := access.AsUser("alice")
			if got := pg.NoteFolder(alice); got != c.folder {
				t.Errorf("no folder is %q, want %q", got, c.folder)
			}
			var moved string
			var err error
			pg.WithPagesLocked(func(ph shared.PagesHeld) {
				moved, _, err = pg.MoveQuicknote(ph, alice, note, "", "Idea", false, "", "")
			})
			if moved != c.moved || (err == nil) != (c.moved != "") {
				t.Errorf("moved to %q, %v; want %q", moved, err, c.moved)
			}
		})
	}
}
