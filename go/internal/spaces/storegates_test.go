package spaces

// The gates of spaces by a page's name on whichever store keeps the wiki
// (Access.PageNamed, as content's since B6.8c3): Share…'s targets and a
// group's home, on SQLite too, which keeps no page as a file.

import (
	"slices"
	"testing"
	"zonewiki/internal/access"
)

// Share… offers alice's Private for a page of hers in the garden, on
// every store, but not where a page is there already.
func TestShareTargetsAreOfferedOnEveryStore(t *testing.T) {
	wk := spacesOpsWiki(t)
	spacesByHand(t, wk, "spaces/garden/beds.md", "# P\n") // spacesOpsWiki's, in the store that keeps the wiki
	alice := access.AsUser("alice")
	offered := func() []string {
		var slugs []string
		for _, st := range wk.ShareTargets(alice, "spaces/garden/beds") {
			slugs = append(slugs, st.Slug)
		}
		return slugs
	}
	if got := offered(); !slices.Contains(got, "spaces/~/alice/beds") {
		t.Fatalf("Share… of spaces/garden/beds offers %v, not her Private", got)
	}
	spacesByHand(t, wk, "spaces/~/alice/beds.md", "# Mine\n")
	if got := offered(); slices.Contains(got, "spaces/~/alice/beds") {
		t.Errorf("offered onto her page there: %v", got)
	}
}

// A group's home is made by a member who writes there, on every store;
// one who only reads, or isn't in it, makes none.
func TestAGroupsHomeIsMadeOnEveryStore(t *testing.T) {
	wk := spacesOpsWiki(t)
	spacesWriteSpace(t, wk, "shed", "members = alice:owns, frank:reads\n")
	for _, who := range []string{"frank", "bob"} {
		_, unlockPages := wk.LockPages()
		err := wk.MakeGroupHomeOp(access.AsUser(who), "shed")
		unlockPages()
		if err == nil || spacesThere(t, wk, "spaces/shed/index.md") {
			t.Fatalf("%s made the home: %v", who, err)
		}
	}
	_, unlockPages := wk.LockPages()
	err := wk.MakeGroupHomeOp(access.AsUser("alice"), "shed")
	unlockPages()
	if err != nil {
		t.Fatal(err)
	}
	if got := spacesTextOf(t, wk, "spaces/shed/index.md"); got != wk.SpaceHomeText("shed") {
		t.Errorf("the home holds %q", got)
	}
}
