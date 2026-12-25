package shared

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/place"
)

// A folder moved into a narrowed main space takes no watch of it along for
// who is outside: also where the wiki's guide pulls in the page named
// "page" of its new folder, which bob reads, his watch of the folder is
// dropped, never left naming where it went; nor may he watch it.
func TestAFoldersWatchIsMovedByItsPlaceNotByAPageInIt(t *testing.T) {
	cn := testShared(t, map[string]string{
		"main/wiki-guide": "# Guide\n\n@plans/page.md\n", "main/plans/page": "# Page\n", "main/plans/hidden": "# H\n",
	})
	accesstest.Groups(t, cn.Access, nil, "alice:dev", "bob:dev")
	accesstest.WriteSpace(t, cn.Access, place.MainSpaceFile, "members = alice:owns\n")
	cn.ForgetGuideReadings([]string{filepath.Join(cn.WikiRoot(), "main", "wiki-guide.md")})
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	if !cn.CanSee(bob, "main/plans/page") || cn.CanSee(bob, "main/plans/hidden") {
		t.Fatal("bob reads the guide's page of the folder, and not its other")
	}
	if cn.WatchesFolder(bob, "main/plans") || !cn.WatchesFolder(alice, "main/plans") {
		t.Error("the folder is alice's to watch, not bob's")
	}
	for _, user := range []string{"alice", "bob"} {
		cn.ChangeWatches(user, func(w *Watched) bool { w.Watch = map[string]int64{"dev/plans/": 1}; return true })
	}
	moves := map[string]string{"dev/plans/hidden": "main/plans/hidden"}
	if !cn.WatchesMoved(alice, moves, "dev/plans", "main/plans", false) {
		t.Fatal("the watches couldn't be moved")
	}
	if w := cn.WatchesOf("bob").Watch; len(w) != 0 {
		t.Errorf("bob's watches after the move: %v, want none", w)
	}
	if w := cn.WatchesOf("alice").Watch; len(w) != 1 || w["main/plans/"] == 0 {
		t.Errorf("alice's watches after the move: %v, want main/plans/", w)
	}
}

// A watch of a whole private space stays on it when its user moves all of
// its pages out, as the space stays: moved into dev's top it would be a
// watch of all of dev. The watches of its pages and of the folders in it
// follow.
func TestAWatchOfAPrivateSpaceStaysWhenItsPagesMove(t *testing.T) {
	for to, want := range map[string]string{"dev": "dev/a dev/trips/ ~/alice/journal/", "dev/j": "dev/j/a dev/j/trips/ ~/alice/journal/"} {
		cn := testShared(t, map[string]string{"~/alice/journal/a": "# A\n", "~/alice/journal/trips/b": "# B\n"})
		accesstest.Groups(t, cn.Access, nil, "alice:dev")
		accesstest.WriteSpace(t, cn.Access, "~alice/journal", "title = Journal\n")
		cn.ChangeWatches("alice", func(w *Watched) bool {
			w.Watch = map[string]int64{"~/alice/journal/": 1, "~/alice/journal/a": 1, "~/alice/journal/trips/": 1}
			return true
		})
		moves := map[string]string{"~/alice/journal/a": to + "/a", "~/alice/journal/trips/b": to + "/trips/b"}
		if !cn.WatchesMoved(access.AsUser("alice"), moves, "~/alice/journal", to, false) {
			t.Fatal("the watches couldn't be moved")
		}
		if got := strings.Join(slices.Sorted(maps.Keys(cn.WatchesOf("alice").Watch)), " "); got != want {
			t.Errorf("alice's watches after the move to %s: %s, want %s", to, got, want)
		}
	}
}
