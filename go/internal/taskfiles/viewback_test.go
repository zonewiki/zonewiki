package taskfiles

import (
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// A start's ArchiveOldClosed lands its files as a write does: the view
// is free while the landing waits for the store (a reader waits for the
// files, never for git), taken while the store places them (Placing),
// and every file is there after. A landing placed and not committed is
// logged, not dropped. It swaps os.Stderr: never in parallel.
func TestArchiveOldClosedGivesTheViewBackBeforeItsCommit(t *testing.T) {
	f := newStore(t)
	f.now = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	f.write(t, "", []*Task{task("open", taskmodel.SharedOwner(), "")}, []*Task{task("dec", taskmodel.SharedOwner(), "2026-12-01T00:00:00")}, "Write")
	f.now = time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	var free, placing bool
	land := f.Land
	f.Land = func(user string, message commitwords.Subject, in PartWords, tasks Touches, l storage.Landing) (storage.Landed, error) {
		if free = f.view.TryRLock(); free {
			f.view.RUnlock()
		}
		on := l.Placing
		l.Placing = func() func() {
			placed := on()
			placing = !f.view.TryRLock()
			return placed
		}
		d, err := land(user, message, in, tasks, l)
		if err == nil {
			err = fmt.Errorf("%w: index.lock exists", storage.ErrNotCommitted)
		}
		return d, err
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
	err = f.ArchiveOldClosed(f.EveryOwner(), rewrittenWords, archivedWords)
	os.Stderr = was
	w.Close()
	if err != nil || !free || !placing {
		t.Errorf("%v: the view free before the landing %v, held while placing %v", err, free, placing)
	}
	if !strings.Contains(f.text(t, "main/_tasks/closed-2026-12.json"), `"id": "dec"`) {
		t.Errorf("no archive of december")
	}
	if log := <-logged; !strings.Contains(log, archivedWords) || !strings.Contains(log, "index.lock exists") {
		t.Errorf("the landing not committed isn't logged: %q", log)
	}
}
