package spaces

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// spacesSpacedWiki: testSpaces' wiki of pages (by their rels) on the
// stores main, dev, ~/alice/home and ~/alice/journal under SpaceStores,
// each store's folder made; the wiki's guide's reading forgotten, so it is
// read under that layout. Skipped where the wiki is kept in another store.
func spacesSpacedWiki(t *testing.T, pages map[string]string) *spacesTestWiki {
	t.Helper()
	return spacesSpacedWikiOn(t, pages, "main", "dev", "~/alice/home", "~/alice/journal")
}

// spacesSpacedWikiOn: spacesSpacedWiki on the stores keys.
func spacesSpacedWikiOn(t *testing.T, pages map[string]string, keys ...storage.StoreKey) *spacesTestWiki {
	t.Helper()
	if store.OpenerInUse() != nil {
		t.Skip("the wiki kept in another store is never split")
	}
	w := testSpaces(t, pages)
	for _, k := range keys {
		if err := os.MkdirAll(filepath.Join(w.Content.Cfg.Data, filepath.FromSlash(string(k))), 0o777); err != nil {
			t.Fatal(err)
		}
	}
	w.Content.SplitStores(place.SpaceStores, keys)
	w.Content.GuidePulls.Lock()
	w.Content.GuidePulls.Slugs = nil
	w.Content.GuidePulls.Unlock()
	return w
}

// Under SpaceStores the wiki's guide's own files are at the top of main
// (main/wiki-guide, main/AGENTS), not counted among the pages it pulls
// in where one pulls in another; a page it pulls in there is, as under
// OneStore (TestTheGuidesPulledPagesAreCountedOnEveryStore).
func TestSpacedGuidePulledPagesLeaveOutMainsTop(t *testing.T) {
	w := spacesSpacedWiki(t, map[string]string{"main/wiki-guide": "# Guide\n@notes.md\n@gone.md\n@AGENTS.md\n",
		"main/notes": "# Notes\n", "main/AGENTS": "# Top\n"})
	if n := w.guidePulledPages(); n != 1 {
		t.Errorf("pulled pages there: %d, want 1 (main/notes): %v", n, w.WikiGuidePulls())
	}
}

// Under SpaceStores the pages of a private space's folder are its store's
// alone, as spelled: none of the personal space's folder of that name, and
// a folder spelled otherwise (~/alice/Journal) has none, never journal's
// folded to it (privateFolderPages).
func TestSpacedPrivateFolderPagesAreTheFoldersAsSpelled(t *testing.T) {
	w := spacesSpacedWiki(t, map[string]string{"~/alice/journal/day": "# Day\n", "~/alice/home/journal/z": "# Z\n", "main/x": "# X\n"})
	pages, err := w.privateFolderPages("~/alice/journal")
	if err != nil || len(pages) != 1 || pages[0].Slug != "~/alice/journal/day" {
		t.Errorf("~/alice/journal: %v, %v; want ~/alice/journal/day alone", pages, err)
	}
	for _, folder := range []string{"~/alice/Journal", "~/Alice/journal", "~/alice/journal/../journal"} {
		if pages, err := w.privateFolderPages(folder); len(pages) != 0 {
			t.Errorf("%s: %v, %v; want none", folder, pages, err)
		}
	}
}

// Under SpaceStores the pages a space holds are counted by its store's
// folder (dev/...), the main space's by main/; none of a user's folder is
// a made space's (spacePages).
func TestSpacedSpacePagesCountEachStoresPages(t *testing.T) {
	w := spacesSpacedWiki(t, map[string]string{"main/a": "# A\n", "main/b/c": "# C\n", "dev/x": "# X\n", "dev/y/z": "# Z\n",
		"~/alice/home/p": "# P\n", "~/alice/journal/q": "# Q\n"})
	got := w.spacePages(&shared.Req{User: access.AsUser("alice")})
	if want := map[string]int{place.MainSpaceFile: 2, "dev": 2}; !maps.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

// Under SpaceStores a space's name is taken by its store's folder: dev
// is, ops (no store, no file) isn't, and Dev, no store's key, is taken:
// a folder the store can't answer for is never free (FolderLies).
func TestSpacedSpaceNameTakenByTheFolderAsSpelled(t *testing.T) {
	w := spacesSpacedWiki(t, map[string]string{"dev/x": "# X\n"})
	for name, want := range map[string]bool{"dev": true, "Dev": true, "ops": false} {
		if got := w.SpaceNameTaken(name); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
}

// Under SpaceStores Move to space… of dev/notes offers the same path in
// main's folder (main/notes) and in alice's personal space's
// (~/alice/home/notes), never at the wiki's top (ShareTargets,
// pathInPlace).
func TestSpacedShareTargetsKeepThePathInEachFolder(t *testing.T) {
	w := spacesSpacedWiki(t, map[string]string{"dev/notes": "# Notes\n", "main/x": "# X\n"})
	w.Settings().Users = map[string]*people.User{"alice": {Name: "alice"}}
	spacesWriteSpace(t, w, "dev", "members = alice:owns\n")
	w.TakeSpacesNow()
	got := map[string]bool{}
	for _, st := range w.ShareTargets(access.AsUser("alice"), "dev/notes") {
		got[st.Slug] = true
	}
	if !got["main/notes"] || !got["~/alice/home/notes"] || got["notes"] || len(got) != 2 {
		t.Errorf("targets %v, want main/notes and ~/alice/home/notes", got)
	}
	if rest, ok := pathInPlace(w.Layout(), access.SpacePlace("dev"), "dev/a/../notes"); ok && rest != "a/../notes" {
		t.Errorf("an unclean slug: %q, cleaned", rest)
	}
}

// Under SpaceStores Only me of home is refused by its name, never read as
// the personal space's folder (keepPlainListsFind, privateFolderRefused).
func TestSpacedOnlyMeOfHomeIsRefusedByItsName(t *testing.T) {
	w := spacesSpacedWiki(t, map[string]string{"~/alice/home/day": "# Day\n"})
	_, err := w.keepPlainListsFind(access.AsUser("alice"), "home", func(string) {})
	if _, refused := refusal.RefusalOf(err); !refused {
		t.Errorf("home: %v, want refused by its name", err)
	}
}

// spacesSpacedPagesStay: t fails unless every slug of pages is still there.
func spacesSpacedPagesStay(t *testing.T, w *spacesTestWiki, pages map[string]string) {
	t.Helper()
	for rel := range pages {
		if _, err := os.Stat(filepath.Join(w.Cfg.Data, filepath.FromSlash(rel)+".md")); err != nil {
			t.Errorf("%s is gone", rel)
		}
	}
}

// Under SpaceStores a made space whose name is no store's key (spaces:
// a space's name, but no folder there) has no folder, never read as the
// wiki's top: Make private, its question's yes and End of it are refused
// and nothing moves; nor is an ended one of that name restored
// (planMakePrivate, makePrivateAgain, planSpaceEnd, restoreAsk).
func TestSpacedSpaceWithNoFolderIsRefusedNeverTheWholeWiki(t *testing.T) {
	pages := map[string]string{"main/x": "# X\n", "dev/y": "# Y\n", "~/alice/home/z": "# Z\n"}
	w := spacesSpacedWiki(t, pages)
	w.Settings().Users = map[string]*people.User{"alice": {Name: "alice"}}
	spacesWriteSpace(t, w, "spaces", "members = alice:owns\n")
	alice := access.AsUser("alice")
	if mk, err := w.planMakePrivate(alice, "spaces", false); err == nil {
		t.Errorf("Make private: planned from %q, %d moves, want refused", mk.from, len(mk.moves))
	}
	if yes := w.MakePrivateYes(alice, "spaces"); yes != "" {
		t.Errorf("Make private's yes: %q, want none", yes)
	}
	sp := mustSpace(t, w, "spaces")
	if again, _, moves, err := w.makePrivateAgain(alice, sp, access.SpacePlace("spaces")); err == nil {
		t.Errorf("Make private again: %v, %d moves, want refused", again, len(moves))
	}
	for _, pg := range []string{SpacePagesDelete, SpacePagesMove} {
		if end, err := w.planSpaceEnd(alice, "spaces", pg, "dev", "old"); err == nil {
			t.Errorf("End (%s): planned from %q, %d pages, want refused", pg, end.from, len(end.paths))
		}
	}
	spacesWriteSpace(t, w, "spaces", "members = alice:owns\nended = yes\n")
	if ask, err := w.restoreAsk(alice, mustSpace(t, w, "spaces")); err == nil {
		t.Errorf("Restore: asked %v, want refused", ask)
	}
	spacesSpacedPagesStay(t, w, pages)
}

// Under SpaceStores Make private of dev is refused where alice's private
// space's folder of its name (~/alice/dev) holds pages beside dev's
// (folderInTheWay), with dev empty too, as no stop leaves a folder with
// no private space's file; once that is there it finishes a Make private
// that stopped (makePrivateAgain), its moves none.
func TestSpacedMakePrivateReadsThePrivateSpacesStore(t *testing.T) {
	pages := map[string]string{"dev/x": "# X\n", "~/alice/dev/y": "# Y\n"}
	w := spacesSpacedWikiOn(t, pages, "main", "dev", "~/alice/home", "~/alice/dev")
	w.Settings().Users = map[string]*people.User{"alice": {Name: "alice"}}
	spacesWriteSpace(t, w, "dev", "members = alice:owns\n")
	alice := access.AsUser("alice")
	_, err := w.planMakePrivate(alice, "dev", false)
	if !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("with ~/alice/dev/y there: %v, want refused as there", err)
	}
	spacesSpacedPagesStay(t, w, pages)
	if err := os.Remove(filepath.Join(w.Content.Cfg.Data, "dev", "x.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.planMakePrivate(alice, "dev", false); !spacesRefusedWith(err, refusal.RefusedExists) {
		t.Errorf("dev empty, no file of ~/alice/dev: %v, want refused as there", err)
	}
	spacesWriteSpace(t, w, "~alice/dev", "title = Dev\n")
	again, there, moves, err := w.makePrivateAgain(alice, mustSpace(t, w, "dev"), access.SpacePlace("dev"))
	if err != nil || !again || !there || len(moves) != 0 {
		t.Errorf("dev empty: again %v, there %v, moves %v, %v; want again, nothing to move", again, there, moves, err)
	}
}

// Under SpaceStores End of dev plans from dev's own store, every page of
// it and none of main's; Make private of dev, emptied, plans from there
// into alice's private store ~/alice/dev (with pages it is refused
// there: ~/alice/dev isn't hers to write until her space is made, an
// open point of R7h's report); Restore of dev ended asks without
// refusing (planSpaceEnd, planMakePrivate, makePrivateFolders,
// restoreAsk).
func TestR7hSpacedPlansReadTheSpacesStore(t *testing.T) {
	pages := map[string]string{"dev/x": "# X\n", "dev/sub/y": "# Y\n", "main/z": "# Z\n", "~/alice/home/h": "# H\n"}
	w := spacesSpacedWikiOn(t, pages, "main", "dev", "~/alice/home", "~/alice/dev")
	w.Settings().Users = map[string]*people.User{"alice": {Name: "alice"}}
	spacesWriteSpace(t, w, "dev", "members = alice:owns\n")
	alice := access.AsUser("alice")
	data := w.Content.Cfg.Data
	want := []string{filepath.Join(data, "dev", "sub", "y.md"), filepath.Join(data, "dev", "x.md")}
	end, err := w.planSpaceEnd(alice, "dev", SpacePagesDelete, "", "")
	if got := slices.Sorted(slices.Values(end.paths)); err != nil || end.from != "dev" || !end.holds || !slices.Equal(got, want) {
		t.Errorf("End of dev: from %q, holds %v, paths %v, %v; want from dev, %v", end.from, end.holds, got, err, want)
	}
	spacesSpacedPagesStay(t, w, pages)
	for _, f := range want {
		if err := os.Remove(f); err != nil {
			t.Fatal(err)
		}
	}
	mk, err := w.planMakePrivate(alice, "dev", false)
	if err != nil || mk.from != "dev" || mk.to != "~/alice/dev" || len(mk.paths) != 0 {
		t.Errorf("Make private of dev: %q to %q, paths %v, %v; want dev to ~/alice/dev, none", mk.from, mk.to, mk.paths, err)
	}
	spacesWriteSpace(t, w, "dev", "members = alice:owns\nended = yes\n")
	if _, err := w.restoreAsk(alice, mustSpace(t, w, "dev")); err != nil {
		t.Errorf("Restore of dev: %v, want its question", err)
	}
}
