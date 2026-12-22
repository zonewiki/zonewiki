package shared

import (
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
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
	withGroups(t, cn, nil, "alice:dev", "bob:dev")
	writeSpace(t, cn, place.MainSpaceFile, "members = alice:owns\n")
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
