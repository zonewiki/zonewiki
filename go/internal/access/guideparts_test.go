package access

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/store/storetest"
)

// guidePartsPages: a page in each place, and guides.
var guidePartsPages = map[string]string{
	"main/b": "# B\n", "main/notes/AGENTS": "# Style\n", "main/notes/style": "# Style\n",
	"dev/AGENTS": "# Style\n", "dev/b": "# B\n", "dev/style": "# Style\n",
	"zeta/AGENTS": "# Style\n", "zeta/b": "# B\n", "zeta/style": "# Style\n",
	"~/alice/home/b": "# B\n", "~/alice/plans/b": "# B\n", "~/bob/home/b": "# B\n",
}

// guidePartsWiki: alice edits in zeta, bob in dev and zeta, carol owns
// both, dana is an admin in neither; guidePartsPages in it, with git's
// history where the wiki is kept on it.
func guidePartsWiki(t *testing.T) *Access {
	t.Helper()
	ac := testAccess(t, guidePartsPages)
	configAccessTake(t, ac, storetest.EntriesUser("alice", "")+storetest.EntriesUser("bob", "")+storetest.EntriesUser("carol", "")+storetest.EntriesUser("dana", "role = admin\n"))
	writeSpace(t, ac, "dev", "members = bob, carol:owns\n")
	writeSpace(t, ac, "zeta", "members = alice, bob, carol:owns\n")
	writeSpace(t, ac, "~alice/plans", "title = Plans\n")
	storetest.GitOn(t, ac.Store)
	return ac
}

// guidePartsUnlisted: the folder of a store can't be listed from now on:
// on git it can't be read, in the SQLite store the row of its page b is damaged.
func guidePartsUnlisted(t *testing.T, ac *Access, folder string) {
	t.Helper()
	if storetest.KeptWhole() {
		seenStoresDamage(t, ac, folder+"/b.md")
		return
	}
	shut := filepath.Join(ac.Cfg.Data, filepath.FromSlash(folder))
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
}

// guidePartsUntold: a wiki whose parts can't be told: its folder just
// taken, its stores not scanned yet; in the SQLite store its spaces' files
// not listed.
func guidePartsUntold(t *testing.T) *Access {
	t.Helper()
	ac := testAccess(t, nil)
	if !storetest.KeptWhole() {
		mustDo(t, ac.TakeFolder(ac.Cfg))
		return ac
	}
	dir := ac.StatePath("spaces")
	mustDo(t, os.Chmod(dir, 0))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	configAccessTake(t, ac, storetest.EntriesUser("alice", "")) // the files read again
	return ac
}

// The parts are the same in both stores, each one place's folder, as
// PlaceOf says: the main space, a made space, one ended, one whose file
// can't be read, each personal space, and each private space, one closed
// and one whose file can't be read too. A folder in a user's that has no
// space's file is in no part, and no one's.
func TestEveryPartIsOnePlacesFolder(t *testing.T) {
	ac := guidePartsWiki(t)
	writeSpace(t, ac, "gone", "members = carol:owns\nended = yes\n")
	writeSpace(t, ac, "~alice/shut", "title = Shut\nended = yes\n")
	for _, name := range []string{"torn", "~alice/rent"} {
		writeSpace(t, ac, name, "title = Torn\n")
		file := ac.StatePath("spaces", filepath.FromSlash(name))
		if err := os.Chmod(file, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(file, 0o600) })
	}
	ac.TakeSpacesNow()
	places := map[string]place.Place{
		"main": place.Everyone(), "dev": SpacePlace("dev"), "zeta": SpacePlace("zeta"), "gone": SpacePlace("gone"), "torn": SpacePlace("torn"),
		"~/alice/plans": {Kind: place.OfUser, Name: "alice", Space: "plans"}, "~/alice/shut": {Kind: place.OfNoOne}, "~/alice/rent": {Kind: place.OfNoOne},
	}
	for _, user := range []string{"alice", "bob", "carol", "dana"} {
		places["~/"+user+"/home"] = place.Place{Kind: place.OfUser, Name: user}
	}
	storetest.GitOn(t, ac.Store, "gone", "torn", "~/alice/shut", "~/alice/rent", "~/carol/home", "~/dana/home") // the stores no page is in yet
	parts, err := ac.EveryPart()
	if want := slices.Sorted(maps.Keys(places)); err != nil || !slices.Equal(parts, want) {
		t.Fatalf("the parts: %q, %v; want %q", parts, err, want)
	}
	for _, folder := range parts {
		if got := ac.PlaceOf(folder + "/page"); got != places[folder] {
			t.Errorf("%s is the place %+v; want %+v", folder, got, places[folder])
		}
	}
	if got := ac.PlaceOf("~/alice/trips/page"); got.Kind != place.OfNoOne {
		t.Errorf("~/alice/trips, in no part, is the place %+v; want no one's", got)
	}
}

// Where the parts can't be told it is the error, never fewer: a folder not
// scanned yet, and in the SQLite store the spaces' files not listed.
func TestEveryPartUntoldIsAnError(t *testing.T) {
	if storetest.KeptWhole() {
		ac := guidePartsWiki(t)
		alices := ac.StatePath("spaces", "~alice")
		if err := os.Chmod(alices, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(alices, 0o700) })
		ac.TakeSpacesNow()
		if parts, err := ac.EveryPart(); err == nil {
			t.Errorf("alice's private spaces' files not listed: %q, no error", parts)
		}
		dir := ac.StatePath("spaces")
		if err := os.Chmod(dir, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
		configAccessTake(t, ac, storetest.EntriesUser("alice", "")) // the files read again
		if parts, err := ac.EveryPart(); err == nil {
			t.Errorf("the spaces' files not listed: %q, no error", parts)
		}
	}
	if parts, err := guidePartsUntold(t).EveryPart(); err == nil {
		t.Errorf("the parts can't be told: %q, no error", parts)
	}
}

// The pages of the parts asked for alone: a part take refuses isn't listed,
// so one that can't be is told of only where take accepts it, the other
// parts' pages handed out all the same.
func TestPartPagesListsThePartsTakenAloneOnSQLiteToo(t *testing.T) {
	ac := guidePartsWiki(t)
	listed := func(take func(place.Place) bool) (slugs, unlisted []string) {
		pages, parts := ac.PartPages(take)
		for _, p := range pages {
			slugs = append(slugs, p.Slug)
		}
		for _, u := range parts {
			unlisted = append(unlisted, u.Folder)
		}
		slices.Sort(slugs)
		return slugs, unlisted
	}
	all := slices.Sorted(maps.Keys(guidePartsPages))
	in := func(folders ...string) []string {
		return slices.DeleteFunc(slices.Clone(all), func(slug string) bool {
			return !slices.ContainsFunc(folders, func(f string) bool { return strings.HasPrefix(slug, f+"/") })
		})
	}
	everything := func(place.Place) bool { return true }
	notDev := func(p place.Place) bool { return p != ac.PlaceIn("dev") }
	if got, unlisted := listed(everything); !slices.Equal(got, all) || unlisted != nil {
		t.Errorf("all taken: %q, unlisted %q; want %q", got, unlisted, all)
	}
	guidePartsUnlisted(t, ac, "dev")
	others := in("main", "zeta", "~")
	if got, unlisted := listed(notDev); !slices.Equal(got, others) || unlisted != nil {
		t.Errorf("all but dev taken: %q, unlisted %q; want %q", got, unlisted, others)
	}
	got, unlisted := listed(everything)
	if got = slices.DeleteFunc(got, func(slug string) bool { return strings.HasPrefix(slug, "dev/") }); !slices.Equal(got, others) || !slices.Equal(unlisted, []string{"dev"}) {
		t.Errorf("all taken, dev broken: %q, unlisted %q; want %q, dev", got, unlisted, others)
	}
	if got, unlisted := listed(func(p place.Place) bool { return p.WikiGuide() }); !slices.Equal(got, in("main")) || unlisted != nil {
		t.Errorf("the wiki's guide's place taken: %q, unlisted %q; want the main space's, which it lies in", got, unlisted)
	}
}

// Where the parts can't be told the wiki is listed as one, and a listing of
// it that fails is of no part.
func TestSQLitePartPagesListsTheWholeWhereThePartsArentTold(t *testing.T) {
	if !storetest.KeptWhole() {
		t.Skip("on git the table that can't tell the stores can't list them either")
	}
	ac := guidePartsWiki(t)
	alices := ac.StatePath("spaces", "~alice")
	if err := os.Chmod(alices, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(alices, 0o700) })
	ac.TakeSpacesNow()
	none := func(place.Place) bool { return false }
	if pages, unlisted := ac.PartPages(none); len(pages) != len(guidePartsPages) || unlisted != nil {
		t.Errorf("%v, unlisted %v; want every page", pages, unlisted)
	}
	guidePartsUnlisted(t, ac, "dev")
	if _, unlisted := ac.PartPages(none); len(unlisted) != 1 || unlisted[0].Folder != "" || unlisted[0].Err == nil {
		t.Errorf("unlisted %v; want one of no folder", unlisted)
	}
}

// A part that comes while the others are listed is one unlisted of
// no folder: what is in it wasn't looked at.
func TestPartPagesTellsOfPartsChangedMeanwhileOnSQLiteToo(t *testing.T) {
	ac, changed := guidePartsWiki(t), false
	_, unlisted := ac.PartPages(func(p place.Place) bool {
		if !changed {
			changed = true
			writeSpace(t, ac, "late", "members = bob\n")
			ac.TakeSpacesNow()
			if !storetest.KeptWhole() {
				if err := os.MkdirAll(filepath.Join(ac.Cfg.Data, "late"), 0o755); err != nil {
					t.Fatal(err)
				}
				storetest.GitOn(t, ac.Store, "late")
			}
		}
		return p == ac.PlaceIn("dev")
	})
	if len(unlisted) != 1 || unlisted[0].Folder != "" || !errors.Is(unlisted[0], errPartsChanged) {
		t.Errorf("unlisted %v; want the parts changed", unlisted)
	}
}
