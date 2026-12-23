//go:build unix

package store

import (
	"context"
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
	// A raw store: TakeFolder of a folder before its start.
	st, err := NewIn(t.TempDir(), map[string]string{"index": "# Home\n"}, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	if err := st.TakeFolder(st.Cfg); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.OpenPages(rescanRules).Read(context.Background(), "index"); err != nil {
		t.Fatal(err)
	}
	next := t.TempDir()
	for name, text := range map[string]string{"p.md": "# P\n", OldFormatFileName: "3\n"} {
		if err := os.WriteFile(filepath.Join(next, name), []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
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
	_, _, readErr := st.OpenPages(rescanRules).Read(context.Background(), "p")
	_, _ = w.WriteString(`{"step":"` + FormatJournalStage + `"}`)
	_ = w.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if readErr == nil {
		t.Error("a read while the folder is taken served the new folder's page with the old table")
	}
}
