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

// Restore of an ended space, one Make private ended (ended = private)
// too, answers a user who was never in it as for a space that was never
// there: not found, the same words, never its title nor "closed for
// good" (RestoreSpaceOp). Its owner, and an admin outside it, are told
// why it isn't restored.
func TestRestoreOfAnEndedSpaceIsNoSpaceToAnOutsider(t *testing.T) {
	wk := spacesSpacesWiki(t)
	spacesWriteSpace(t, wk, "attic", "title = The attic\nmembers = alice:owns\nended = private\n")
	spacesWriteSpace(t, wk, "loft", "title = The loft\nmembers = alice:owns\nended = yes\n")
	if wk.Settings().IsAdmin("frank") || !wk.Settings().IsAdmin("dana") {
		t.Fatal("frank is an admin, or dana isn't")
	}
	frank := access.AsUser("frank")
	never := wk.RestoreSpaceOp(frank, "nothere", "")
	if !errors.Is(never, refusal.ErrNotFound) {
		t.Fatalf("a space never there: %v", never)
	}
	for _, name := range []string{"attic", "loft"} {
		if err := wk.RestoreSpaceOp(frank, name, ""); !errors.Is(err, refusal.ErrNotFound) || err.Error() != never.Error() {
			t.Errorf("%s: frank is told %v", name, err)
		}
	}
	for _, who := range []string{"alice", "dana"} {
		if err := wk.RestoreSpaceOp(access.AsUser(who), "attic", ""); errors.Is(err, refusal.ErrNotFound) || !strings.Contains(fmt.Sprint(err), "The attic") {
			t.Errorf("%s is told %v", who, err)
		}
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
	if _, err := spacesEndIt(t, wk, alice, "garden", SpacePagesDelete, "", ""); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(wk.RestoreSpaceOp(alice, "garden", "")); !strings.Contains(got, "#chores") {
		t.Errorf("alice is asked %q", got)
	}
	if got := fmt.Sprint(wk.RestoreSpaceOp(dana, "garden", "")); strings.Contains(got, "chores") || !strings.Contains(got, "1 task list") {
		t.Errorf("an admin outside is asked %q", got)
	}
}
