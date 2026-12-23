package tasks

import (
	"testing"
	"zonewiki/internal/shared/sharedtest"
)

// Every exported method of Tasks that takes a PagesHeld refuses another
// wiki's value by its own first check, before it reads or writes
// anything (sharedtest.EveryTakerRefuses).
func TestEveryTasksTakerRefusesAnotherWikisLock(t *testing.T) {
	t.Parallel()
	tk, other := testTasks(t, nil), testTasks(t, nil)
	if n := sharedtest.EveryTakerRefuses(t, tk, sharedtest.HoldPages(t, other)); n < 15 {
		t.Errorf("%d takers of a PagesHeld called, under the 15 of today (Tasks' own 10 and Shared's 5): the reflection misses some", n)
	}
}
