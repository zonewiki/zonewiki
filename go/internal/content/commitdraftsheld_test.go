package content

import (
	"strings"
	"testing"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
)

// The exit's CommitDrafts refuses another wiki's page lock by its own
// first check, also for a task file (whose landing asks for no lock): the
// task write stays uncommitted, still noted as its writer's.
func TestCommitDraftsRefusesAnotherWikisLock(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "a task landing whose commit failed leaves its file placed, uncommitted: SQLite's landing is all or nothing")
	cn, other := importOpContent(t), importOpContent(t)
	rel, path := taskDraftOfAlice(t, cn)
	if err := cn.CommitDrafts(sharedtest.HoldPages(t, other)); err == nil || !strings.HasPrefix(err.Error(), "CommitDrafts: ") {
		t.Errorf("committed under another wiki's lock, or not refused by its own first check: %v", err)
	}
	if !plaintest.Must(cn.IsUncommitted(path)) || draftWriterOf(cn, path) != "alice" {
		t.Errorf("CommitDrafts under another wiki's lock committed %s, or forgot its writer", rel)
	}
}

// Every exported method of Content (its Pages', Tasks' and Shared's
// too) that takes a PagesHeld refuses another wiki's value by its own
// first check, before it reads or writes anything
// (sharedtest.EveryTakerRefuses).
func TestEveryContentTakerRefusesAnotherWikisLock(t *testing.T) {
	t.Parallel()
	cn, other := testContent(t, nil), testContent(t, nil)
	if n := sharedtest.EveryTakerRefuses(t, cn, sharedtest.HoldPages(t, other)); n < 55 {
		t.Errorf("%d takers of a PagesHeld called, under the 55 of today (Content's own 5, Pages' 35, Tasks' 10 and Shared's 5): the reflection misses some", n)
	}
}
