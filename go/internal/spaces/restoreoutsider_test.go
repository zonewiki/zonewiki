package spaces

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
)

// Restore of an ended space answers a user who was never in it as for a
// space that was never there: not found, the same words, never its title
// (RestoreSpaceOp).
func TestRestoreOfAnEndedSpaceIsNoSpaceToAnOutsider(t *testing.T) {
	wk := spacesSpacesWiki(t)
	spacesWriteSpace(t, wk, "loft", "title = The loft\nmembers = alice:owns\nended = yes\n")
	if wk.Settings().IsAdmin("frank") || !wk.Settings().IsAdmin("dana") {
		t.Fatal("frank is an admin, or dana isn't")
	}
	frank := access.AsUser("frank")
	never := restoreLocked(wk, frank, "nothere", "")
	if !errors.Is(never, refusal.ErrNotFound) {
		t.Fatalf("a space never there: %v", never)
	}
	if err := restoreLocked(wk, frank, "loft", ""); !errors.Is(err, refusal.ErrNotFound) || err.Error() != never.Error() {
		t.Errorf("frank is told %v", err)
	}
}

// Restore's question counts an ended space's lists to an admin who isn't
// in it, never names them; it names them to its owner (restoreAsk).
func TestRestoreCountsTheListsToAnAdminOutside(t *testing.T) {
	wk := spacesOpsWiki(t)
	alice, dana := access.AsUser("alice"), access.AsUser("dana")
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.CreateListOp(ph, alice, "chores", false, false, "garden", ""); err != nil {
			t.Fatal(err)
		}
	})
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		spacesNewTestTask(ph, t, wk, "bob", "Rake the leaves", false, "list", "garden/chores")
	})
	if err := spacesEndIt(t, wk, alice, "garden"); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(restoreLocked(wk, alice, "garden", "")); !strings.Contains(got, "#chores") {
		t.Errorf("alice is asked %q", got)
	}
	if got := fmt.Sprint(restoreLocked(wk, dana, "garden", "")); strings.Contains(got, "chores") || !strings.Contains(got, "1 task list") {
		t.Errorf("an admin outside is asked %q", got)
	}
}
