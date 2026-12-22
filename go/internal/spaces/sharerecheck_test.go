package spaces

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// What Share…'s yes was to is asked again under the move's locks: changed
// since the yes was checked (a task added, a connection let in that would
// see the space), the question comes anew, saying what is there now, and
// its yes goes through; a task folder that can't be read then refuses it.
// Nothing is moved meanwhile.
func TestShareAsksAnewWhereItsYesNoLongerHolds(t *testing.T) {
	spacesOnDiskOnly(t, "the commit before the move's locks of a page changed by hand, where the test changes what the yes was to")
	alice := access.AsUser("alice")
	for name, c := range map[string]struct {
		change func(t *testing.T, wk *spacesTestWiki)
		anew   bool
	}{
		"a task added": {func(t *testing.T, wk *spacesTestWiki) {
			spacesTasksByHand(t, wk, filepath.Join(wk.TaskFiles.Dir(journalOwner), "lists/reading/tasks.json"),
				&access.Task{ID: "j3", Title: "a book", List: "reading", CreatedAt: "2026-01-01T10:00:00"},
				&access.Task{ID: "j5", Title: "unasked", List: "reading", CreatedAt: "2026-01-01T10:00:00"})
		}, true},
		"a connection let in": {func(t *testing.T, wk *spacesTestWiki) {
			if err := wk.ChangeGrants(func(g []access.Grant) ([]access.Grant, error) {
				return append(g, access.Grant{User: "alice", Client: "Helper", Less: access.Less{NoPrivate: true}, RefreshExpires: wk.Now().Add(time.Hour)}), nil
			}); err != nil {
				t.Fatal(err)
			}
		}, true},
		"the lists unreadable": {func(t *testing.T, wk *spacesTestWiki) {
			writeFiles(t, wk, map[string]string{layouttest.Private("alice", "journal", "_tasks/lists.json"): "{"})
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			wk := journalToShare(t)
			endFilesCommitted(t, wk)
			var ask, anew *shared.AskError
			wk.WithPagesLocked(func(ph shared.PagesHeld) { ask = askShare(t, ph, wk) })
			spacesByHand(t, wk, layouttest.Private("alice", "journal", "day.md"), "# Day, edited\n") // committed before the locks
			changed := false
			wk.Content.Steps = func(store.Step, store.Landing) error {
				if !changed {
					changed = true
					c.change(t, wk)
				}
				return nil
			}
			err := shareYes(wk, ask.Digest())
			wk.Content.Steps = nil
			if !changed {
				t.Fatalf("nothing landed before the locks: %v", err)
			}
			if err == nil || errors.As(err, &anew) != c.anew || c.anew && anew.Digest() == ask.Digest() {
				t.Fatalf("the yes to what was there before: %v", err)
			}
			if wk.PrivateSpaceTitle(alice, "journal") == "" || !spacesThere(t, wk, layouttest.Private("alice", "journal", "day.md")) {
				t.Error("the private space went")
			}
			if !c.anew {
				return
			}
			if err := shareYes(wk, anew.Digest()); err != nil {
				t.Errorf("the yes to the question anew: %v", err)
			}
			if wk.PrivateSpaceTitle(alice, "journal") != "" {
				t.Error("not shared")
			}
		})
	}
}
