// A left draft is written and dropped only under its own wiki's page lock:
// LeaveDraft and DropDraft refuse another Shared's PagesHeld.

package pages

import (
	"testing"
	"zonewiki/internal/shared/sharedtest"
)

// LeaveDraft and DropDraft refuse the lock's value of another wiki: the
// first with an error, the second with a panic, the draft as it was.
func TestDraftsRefuseAnotherWikisLock(t *testing.T) {
	t.Parallel()
	cn, other := testPages(t, nil), testPages(t, nil)
	ph := sharedtest.HoldPages(t, cn)
	withUsers(t, cn, "alice")
	path, kept := "notes/p", "# P\n\nalice's unsaved words\n"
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
