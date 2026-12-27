package spaces

import (
	"testing"
	"zonewiki/internal/shared/sharedtest"
)

// Every exported method of Spaces (its Content's too) that takes a
// PagesHeld refuses another wiki's value by its own first check, with no
// file changed (sharedtest.EveryTakerRefuses).
func TestEverySpacesTakerRefusesAnotherWikisLock(t *testing.T) {
	t.Parallel()
	sps, other := testSpaces(t, nil).Spaces, testSpaces(t, nil).Spaces
	if n := sharedtest.EveryTakerRefuses(t, sps, sps.Cfg.Data, sharedtest.HoldPages(t, other)); n < 62 {
		t.Errorf("%d takers of a PagesHeld called, under the 62 of today: the reflection misses some", n)
	}
}
