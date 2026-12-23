package spaces

import (
	"maps"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// spacesSpacedWiki: testSpaces' wiki of pages (by their rels) on the
// stores main, dev, ~/alice/home and ~/alice/journal in a store per space,
// each store's folder made; the wiki's guide's reading forgotten, so it is
// read under that layout. Skipped where the wiki is kept in another store.
func spacesSpacedWiki(t *testing.T, pages map[string]string) *spacesTestWiki {
	t.Helper()
	return spacesSpacedWikiOn(t, pages, "main", "dev", "~/alice/home", "~/alice/journal")
}

// spacesSpacedWikiOn: spacesSpacedWiki on the stores keys.
func spacesSpacedWikiOn(t *testing.T, pages map[string]string, keys ...storage.StoreKey) *spacesTestWiki {
	t.Helper()
	if storetest.KeptWhole() {
		t.Skip("the wiki kept in another store is never split")
	}
	w := testSpaces(t, pages)
	for _, k := range keys {
		if err := os.MkdirAll(filepath.Join(w.Content.Cfg.Data, filepath.FromSlash(string(k))), 0o777); err != nil {
			t.Fatal(err)
		}
	}
	w.Content.SplitStores(keys)
	w.Content.GuidePulls.Lock()
	w.Content.GuidePulls.Slugs = nil
	w.Content.GuidePulls.Unlock()
	return w
}

// Where each space is a store, the wiki's guide's own files are at the top of main
// (main/wiki-guide, main/AGENTS), not counted among the pages it pulls
// in where one pulls in another; a page it pulls in there is
// (TestTheGuidesPulledPagesAreCountedOnEveryStore).
func TestSpacedGuidePulledPagesLeaveOutMainsTop(t *testing.T) {
	w := spacesSpacedWiki(t, map[string]string{"main/wiki-guide": "# Guide\n@notes.md\n@gone.md\n@AGENTS.md\n",
		"main/notes": "# Notes\n", "main/AGENTS": "# Top\n"})
	if n := w.guidePulledPages(); n != 1 {
		t.Errorf("pulled pages there: %d, want 1 (main/notes): %v", n, w.WikiGuidePulls())
	}
}

// Where each space is a store, the pages a space holds are counted by its store's
// folder (dev/...), the main space's by main/; none of a user's folder is
// a made space's (spacePages).
func TestSpacedSpacePagesCountEachStoresPages(t *testing.T) {
	w := spacesSpacedWiki(t, map[string]string{"main/a": "# A\n", "main/b/c": "# C\n", "dev/x": "# X\n", "dev/y/z": "# Z\n",
		"~/alice/home/p": "# P\n", "~/alice/journal/q": "# Q\n"})
	got := w.spacePages(&shared.Req{User: access.AsUser("alice")})
	if want := map[string]int{place.MainSpaceFile: 2, "dev": 2}; !maps.Equal(got.of, want) || got.unread("dev") || got.unread(place.MainSpaceFile) {
		t.Errorf("%v, want %v", got.of, want)
	}
}

// Where each space is a store, a space's name is taken by its store's folder: dev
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

// Where each space is a store, Move to space… of dev/notes offers the same path in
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
	if rest, ok := pathInPlace(access.SpacePlace("dev"), "dev/a/../notes"); ok && rest != "a/../notes" {
		t.Errorf("an unclean slug: %q, cleaned", rest)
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

// Where each space is a store, a made space whose name is no store's key (spaces:
// a space's name, but no folder there) has no folder, never read as the
// wiki's top: Close of it is refused, nor is a closed one of that name
// reopened (planClose, restoreAsk).
func TestSpacedSpaceWithNoFolderIsRefusedNeverTheWholeWiki(t *testing.T) {
	pages := map[string]string{"main/x": "# X\n", "dev/y": "# Y\n", "~/alice/home/z": "# Z\n"}
	w := spacesSpacedWiki(t, pages)
	w.Settings().Users = map[string]*people.User{"alice": {Name: "alice"}}
	spacesWriteSpace(t, w, "spaces", "members = alice:owns\n")
	alice := access.AsUser("alice")
	if end, err := w.planClose(alice, closing{name: "spaces"}); err == nil {
		t.Errorf("Close: planned from %q, want refused", end.name)
	}
	spacesWriteSpace(t, w, "spaces", "members = alice:owns\nended = yes\n")
	if ask, err := w.restoreAsk(alice, closing{name: "spaces"}, mustSpace(t, w, "spaces")); err == nil {
		t.Errorf("Restore: asked %v, want refused", ask)
	}
	spacesSpacedPagesStay(t, w, pages)
}

// Where each space is a store, Close of dev plans from dev's own store, and Reopen of
// it closed asks without refusing (planClose, restoreAsk).
func TestR7hSpacedPlansReadTheSpacesStore(t *testing.T) {
	pages := map[string]string{"dev/x": "# X\n", "dev/sub/y": "# Y\n", "main/z": "# Z\n", "~/alice/home/h": "# H\n"}
	w := spacesSpacedWikiOn(t, pages, "main", "dev", "~/alice/home")
	w.Settings().Users = map[string]*people.User{"alice": {Name: "alice"}}
	spacesWriteSpace(t, w, "dev", "members = alice:owns\n")
	alice := access.AsUser("alice")
	if _, err := w.planClose(alice, closing{name: "dev"}); err != nil {
		t.Errorf("Close of dev: %v", err)
	}
	spacesSpacedPagesStay(t, w, pages)
	spacesWriteSpace(t, w, "dev", "members = alice:owns\nended = yes\n")
	if _, err := w.restoreAsk(alice, closing{name: "dev"}, mustSpace(t, w, "dev")); err != nil {
		t.Errorf("Restore of dev: %v, want its question", err)
	}
}
