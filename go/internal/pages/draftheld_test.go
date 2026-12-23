// A left draft is written and dropped only under its own wiki's page lock:
// LeaveDraft and DropDraft refuse another Shared's PagesHeld.

package pages

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared/sharedtest"
)

// The landing of other places' re-pointed links refuses another wiki's
// page lock, also with no place to land: never dropped as a place the
// user doesn't see.
func TestLandingTheirLinksRefusesAnotherWikisLock(t *testing.T) {
	t.Parallel()
	cn, other := testPages(t, nil), testPages(t, nil)
	if _, _, err := cn.landTheirs(sharedtest.HoldPages(t, other), access.Asker{}, theirLinks{mine: func(access.Owner) bool { return true }}, "Re-point"); err == nil {
		t.Error("landed under another wiki's lock")
	}
}

// Every exported method of Pages that takes a PagesHeld refuses another
// wiki's value by its own first check, before it reads or writes
// anything (sharedtest.EveryTakerRefuses).
func TestEveryPagesTakerRefusesAnotherWikisLock(t *testing.T) {
	t.Parallel()
	pg, other := testPages(t, nil), testPages(t, nil)
	if n := sharedtest.EveryTakerRefuses(t, pg, sharedtest.HoldPages(t, other)); n < 40 {
		t.Errorf("%d takers of a PagesHeld called, under the 40 of today (Pages' own 35 and Shared's 5): the reflection misses some", n)
	}
}
