package taskfiles

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/storage"
)

// A start's ArchiveOldClosed gives the view back before its commit, as
// CommitFiles does: a reader waits for the files, never for git, and sees
// every file of the write. A commit that fails is logged, not dropped.
// It swaps os.Stderr: never in parallel.
func TestArchiveOldClosedGivesTheViewBackBeforeItsCommit(t *testing.T) {
	f := newStore(t)
	f.now = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	f.write(t, "", []*Task{task("open", "", "")}, []*Task{task("dec", "", "2026-12-01T00:00:00")}, "Write")
	f.now = time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	var free bool
	f.Land = func(user, message string, tasks []string, l storage.Landing) (storage.Landed, error) {
		if free = f.view.TryRLock(); free {
			// What a reader sees here: the archive written, closed.json emptied.
			if !strings.Contains(f.text(t, "_tasks/closed-2026-12.json"), `"id": "dec"`) {
				t.Errorf("a reader during the commit: no archive of december")
			}
			f.view.RUnlock()
		}
		return storage.Landed{}, errors.New("index.lock exists")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stderr
	os.Stderr = w
	logged := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		logged <- string(b)
	}()
	f.ArchiveOldClosed(f.EveryOwner(), rewrittenWords, archivedWords)
	os.Stderr = was
	w.Close()
	if !free {
		t.Error("the view was held during the commit: readers waited for git")
	}
	if log := <-logged; !strings.Contains(log, archivedWords) || !strings.Contains(log, "index.lock exists") {
		t.Errorf("the failed commit isn't logged: %q", log)
	}
}
