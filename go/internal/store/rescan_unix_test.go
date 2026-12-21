//go:build unix

package store

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// While TakeFolder reads a new folder's format file (here a pipe it
// waits on), no reader sees the new folder with the table of the one
// before: every read is refused until the layout is set.
func TestRescanTakeFolderWindowRefuses(t *testing.T) {
	st := testStore(t, map[string]string{"index": "# Home\n"})
	if err := st.TakeFolder(st.Cfg); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.OpenPages(rescanRules).Read(context.Background(), "index"); err != nil {
		t.Fatal(err)
	}
	next := t.TempDir()
	if err := os.WriteFile(filepath.Join(next, "p.md"), []byte("# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(next, FormatFileName)
	if err := syscall.Mkfifo(fifo, 0o666); err != nil {
		t.Skipf("no pipe: %v", err)
	}
	c := *st.Cfg
	c.Data, c.Uploads = next, filepath.Join(next, "_assets")
	done := make(chan error, 1)
	go func() { done <- st.TakeFolder(&c) }()
	for st.rescanData() != next {
		time.Sleep(time.Millisecond)
	}
	if _, _, err := st.OpenPages(rescanRules).Read(context.Background(), "p"); err == nil {
		t.Error("a read while the folder is taken served the new folder's page with the old table")
	}
	for {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			return
		default:
		}
		if f, err := os.OpenFile(fifo, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			_, _ = f.WriteString("3\n")
			_ = f.Close()
		}
		time.Sleep(time.Millisecond)
	}
}

// rescanData: the folder st takes, read under the table's lock.
func (st *Store) rescanData() string {
	st.repos.Lock()
	defer st.repos.Unlock()
	return st.Cfg.Data
}
