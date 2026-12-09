package taskfiles

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// A start's ArchiveOldClosed gives the view back before its commit, as
// CommitFiles does: a reader waits for the files, never for git, and sees
// every file of the write.
func TestArchiveOldClosedGivesTheViewBackBeforeItsCommit(t *testing.T) {
	f := newStore(t)
	f.now = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	f.write(t, "", []*Task{task("open", "", "")}, []*Task{task("dec", "", "2026-12-01T00:00:00")}, "Write")
	f.now = time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	var free bool
	f.Commit = func(user, message string, tasks []string, paths ...string) (string, error) {
		if free = f.view.TryRLock(); free {
			// What a reader sees here: the archive written, closed.json emptied.
			if !strings.Contains(f.text(t, "_tasks/closed-2026-12.json"), `"id": "dec"`) {
				t.Errorf("a reader during the commit: no archive of december")
			}
			f.view.RUnlock()
		}
		return "", errors.New("index.lock exists")
	}
	f.ArchiveOldClosed(f.EveryOwner(), rewrittenWords, archivedWords)
	if !free {
		t.Error("the view was held during the commit: readers waited for git")
	}
}
