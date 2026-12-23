//go:build unix

package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// While TakeFolder reads a new folder (here its format journal, a pipe
// it waits on, read once: FormatCutOffIn), no reader sees the new
// folder with the table of the one before: every read is refused until
// the layout is set. Opening the pipe to write waits for TakeFolder to
// open it to read, so the read below falls in that window, no sleeps.
func TestRescanTakeFolderWindowRefuses(t *testing.T) {
	st := startedStore(t, map[string]string{"main/index": "# Home\n"})
	if _, _, err := st.OpenPages(rescanRules).Read(context.Background(), "main/index"); err != nil {
		t.Fatal(err)
	}
	next := t.TempDir()
	if err := errors.Join(os.Mkdir(filepath.Join(next, "main"), 0o777), os.WriteFile(filepath.Join(next, "main", "p.md"), []byte("# P\n"), 0o666)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(StateDirIn(next), 0o777); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(StateDirIn(next), FormatJournalName)
	if err := syscall.Mkfifo(fifo, 0o666); err != nil {
		t.Skipf("no pipe: %v", err)
	}
	c := *st.Cfg
	c.Data = next
	done := make(chan error, 1)
	go func() {
		err := st.TakeFolder(&c)
		// A TakeFolder that never opened the pipe lets the open below go
		// on (and the test fail) rather than wait for good.
		if r, rerr := os.OpenFile(fifo, os.O_RDONLY|syscall.O_NONBLOCK, 0); rerr == nil {
			_ = r.Close()
		}
		done <- err
	}()
	w, err := os.OpenFile(fifo, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _, readErr := st.OpenPages(rescanRules).Read(context.Background(), "main/p")
	_, _ = w.WriteString(`{"step":"` + FormatJournalStage + `"}`)
	_ = w.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if readErr == nil {
		t.Error("a read while the folder is taken served the new folder's page with the old table")
	}
}
