// A left draft is written and dropped only under its own wiki's page lock:
// LeaveDraft and DropDraft refuse another Shared's PagesHeld.

package pages

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared/sharedtest"
)

// LeaveDraft and DropDraft refuse the lock's value of another wiki: the
// first with an error, the second with a panic, the draft as it was.
func TestDraftsRefuseAnotherWikisLock(t *testing.T) {
	t.Parallel()
	cn, other := testPages(t, nil), testPages(t, nil)
	ph := sharedtest.HoldPages(t, cn)
	withUsers(t, cn, "alice")
	path, kept := "main/notes/p", "# P\n\nalice's unsaved words\n"
	if err := cn.LeaveDraft(ph, "alice", path, kept, "# P\n"); err != nil {
		t.Fatal(err)
	}
	theirs := sharedtest.HoldPages(t, other)
	if err := cn.LeaveDraft(theirs, "alice", path, "other words", "# P\n"); err == nil {
		t.Error("LeaveDraft kept a draft under another wiki's lock")
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("DropDraft ran under another wiki's lock")
			}
		}()
		cn.DropDraft(theirs, "alice", path, kept, "")
	}()
	if d, ok := cn.DraftLeft("alice", path); !ok || d.Content != kept {
		t.Errorf("the draft after the refusals: %+v %v", d, ok)
	}
}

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
