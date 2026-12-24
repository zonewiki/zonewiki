package tasks

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/atomicfile"
)

// A moved task's old copy changed by hand is on disk in the history before a
// write drops it: while the branch can't be synced the write is refused, the
// file as it was.
func TestAnOldCopyIsSyncedBeforeItIsDropped(t *testing.T) {
	tk, path := oldCopyKept(t)
	tk.Cfg.Sync = true
	branch := filepath.Join(tk.Cfg.Data, "main", ".git", strings.TrimSpace(listMove4g2Git(t, tk, "main", "symbolic-ref", "HEAD")))
	was := oldCopyKeptText(t, path)
	broken := errors.New("the disk refuses")
	real := atomicfile.SyncFile
	t.Cleanup(func() { atomicfile.SyncFile = real })
	atomicfile.SyncFile = func(f *os.File) error {
		if f.Name() == branch {
			return broken
		}
		return nil
	}
	if err := oldCopyKeptEdit(tk, "Retitled", false); err == nil || oldCopyKeptText(t, path) != was {
		t.Errorf("not synced: %v, or the file was written", err)
	}
	broken = nil
	if err := oldCopyKeptEdit(tk, "Retitled", false); err != nil {
		t.Error(err)
	}
	oldCopyKeptCheck(t, tk, "synced")
}
