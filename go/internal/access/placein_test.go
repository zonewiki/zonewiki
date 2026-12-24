package access

import (
	"path/filepath"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// A part of the wiki, and a folder in one, is judged by its own place,
// never by a page in it that every user reads as the wiki's guide pulls
// it in: with the main space alice's alone, bob reads the page named
// "page" there and nothing else, and no part of hers counts as seen, a
// made space or a home with a page of that name neither.
func TestAPartIsJudgedByItsPlaceNotByAPageInIt(t *testing.T) {
	ac := testAccess(t, map[string]string{
		"main/wiki-guide": "# Guide\n\n@page.md\n@index.md\n@x.md\n@notes/page.md\n",
		"main/page":       "# Page\n", "main/index": "# Index\n", "main/x": "# X\n", "main/notes/page": "# Page\n", "main/hidden": "# Hidden\n",
		"dev/AGENTS": "@page.md\n", "dev/page": "# Page\n", "dev/b": "# B\n",
		"~/alice/home/AGENTS": "@page.md\n", "~/alice/home/page": "# Page\n", "~/bob/home/b": "# B\n",
	})
	configAccessTake(t, ac, storetest.EntriesUser("alice", "")+storetest.EntriesUser("bob", "")+storetest.EntriesUser("dana", "role = admin\n"))
	writeSpace(t, ac, "dev", "members = alice:owns\n")
	writeSpace(t, ac, place.MainSpaceFile, "members = alice:owns\n")
	ac.ForgetGuideReadings([]string{filepath.Join(ac.WikiRoot(), "main/wiki-guide.md")})
	alice, bob := AsUser("alice"), AsUser("bob")
	for slug, want := range map[string]bool{"main/page": true, "main/notes/page": true, "main/hidden": false, "dev/page": false, "~/alice/home/page": false} {
		if got := ac.CanSee(bob, slug); got != want {
			t.Fatalf("bob sees %s: %v, want %v", slug, got, want)
		}
	}
	bobs, err := ac.SeenScope(bob)
	if err != nil {
		t.Fatal(err)
	}
	alices, err := ac.SeenScope(alice)
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{"main", "main/notes", "dev", "~/alice/home"} {
		if bobs.Covers(folder + "/hidden") {
			t.Errorf("bob's scope covers %s", folder)
		}
		if pages, err := ac.SeenPagesStrict(bob, folder); err != nil || len(pages) != 0 {
			t.Errorf("bob's pages under %s: %v, %v; want none", folder, partSlugs(pages), err)
		}
		if ac.SeesIn(bob, folder) || ac.FolderNameFor(bob, folder) != NameUnseen || ac.MayMakePageIn(bob, folder) {
			t.Errorf("bob sees the folder %s", folder)
		}
		if !alices.Covers(folder+"/hidden") || !ac.SeesIn(alice, folder) || ac.FolderNameFor(alice, folder) != NameKept {
			t.Errorf("alice doesn't see the folder %s", folder)
		}
	}
	for key, want := range map[storage.StoreKey]place.Place{"main": place.Everyone(), "dev": SpacePlace("dev"), "~/alice/home": {Kind: place.OfUser, Name: "alice"}} {
		if got := ac.PlaceIn(string(key)); got != want {
			t.Errorf("PlaceIn(%s) = %+v, want %+v", key, got, want)
		}
		if got, ok := ac.storePlace(ac.Settings(), key); !ok || got != want {
			t.Errorf("storePlace(%s) = %+v, %v, want %+v", key, got, ok, want)
		}
	}
}

func partSlugs(pages []pagefiles.PageFile) (out []string) {
	for _, p := range pages {
		out = append(out, p.Slug)
	}
	return out
}
