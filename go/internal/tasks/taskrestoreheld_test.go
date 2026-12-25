package tasks

import (
	"testing"
	"zonewiki/internal/shared/sharedtest"
)

// Every exported method of Tasks that takes a PagesHeld refuses another
// wiki's value by its own first check, with no file changed
// (sharedtest.EveryTakerRefuses).
func TestEveryTasksTakerRefusesAnotherWikisLock(t *testing.T) {
	t.Parallel()
	tk, other := testTasks(t, nil), testTasks(t, nil)
	if n := sharedtest.EveryTakerRefuses(t, tk, tk.Cfg.Data, sharedtest.HoldPages(t, other)); n < 17 {
		t.Errorf("%d takers of a PagesHeld called, under the 17 of today: the reflection misses some", n)
	}
}
