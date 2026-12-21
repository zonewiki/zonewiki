package spaces

// The gates of spaces by a page's name on whichever store keeps the wiki
// (Access.PageNamed, as content's since B6.8c3): Move to space…'s targets and a
// group's home, on SQLite too, which keeps no page as a file.

import (
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
)

// Move to space… offers alice's Private for a page of hers in the garden, on
// every store, but not where a page is there already.
func TestShareTargetsAreOfferedOnEveryStore(t *testing.T) {
	wk := spacesOpsWiki(t)
	spacesByHand(t, wk, layouttest.Space("garden", "beds.md"), "# P\n")   // spacesOpsWiki's, in the store that keeps the wiki
	spacesByHand(t, wk, layouttest.Own("alice", "plans.md"), "# Plans\n") // her personal store made
	alice := access.AsUser("alice")
	offered := func() []string {
		var slugs []string
		for _, st := range wk.ShareTargets(alice, layouttest.Space("garden", "beds")) {
			slugs = append(slugs, st.Slug)
		}
		return slugs
	}
	if got := offered(); !slices.Contains(got, layouttest.Own("alice", "beds")) {
		t.Fatalf("Move to space… of garden/beds offers %v, not her Private", got)
	}
	spacesByHand(t, wk, layouttest.Own("alice", "beds.md"), "# Mine\n")
	if got := offered(); slices.Contains(got, layouttest.Own("alice", "beds")) {
		t.Errorf("offered onto her page there: %v", got)
	}
}

// A group's home is made by a member who writes there, on every store;
// one who only reads, or isn't in it, makes none.
func TestAGroupsHomeIsMadeOnEveryStore(t *testing.T) {
	wk := spacesOpsWiki(t)
	spacesWriteSpace(t, wk, "shed", "members = alice:owns, frank:reads\n")
	for _, who := range []string{"frank", "bob"} {
		var err error
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			err = wk.MakeGroupHomeOp(ph, access.AsUser(who), "shed")
		})
		if err == nil || spacesThere(t, wk, layouttest.Space("shed", "index.md")) {
			t.Fatalf("%s made the home: %v", who, err)
		}
	}
	var err error
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		err = wk.MakeGroupHomeOp(ph, access.AsUser("alice"), "shed")
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := spacesTextOf(t, wk, layouttest.Space("shed", "index.md")); got != wk.SpaceHomeText("shed") {
		t.Errorf("the home holds %q", got)
	}
}
