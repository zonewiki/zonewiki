package gitstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// gitFilesExchange: a and b swapped in one step (renameat2's
// RENAME_EXCHANGE), so neither is ever missing; the test skipped where
// the architecture's call number isn't known here.
func gitFilesExchange(t *testing.T) func(a, b string) error {
	t.Helper()
	nr := map[string]uintptr{"amd64": 316, "arm64": 276}[runtime.GOARCH]
	if nr == 0 {
		t.Skipf("no renameat2 number for %s", runtime.GOARCH)
	}
	return func(a, b string) error {
		pa, err := syscall.BytePtrFromString(a)
		if err != nil {
			return err
		}
		pb, err := syscall.BytePtrFromString(b)
		if err != nil {
			return err
		}
		const atFdcwd, renameExchange = ^uintptr(99), 2 // AT_FDCWD is -100
		if _, _, errno := syscall.Syscall6(nr, atFdcwd, uintptr(unsafe.Pointer(pa)), atFdcwd, uintptr(unsafe.Pointer(pb)), renameExchange, 0); errno != 0 {
			return errno
		}
		return nil
	}
}

// A folder on the way swapped, again and again, for a link to a file
// (never missing in between) makes Stat and Open an error or the file,
// never "not there", and List an error or the folder's file, never none: the look at the way and the open by it meeting a link
// the other didn't see is a change, not a path through a file.
func TestGitstoreFilesLinkSwappedOnWayIsNoNotThere(t *testing.T) {
	exchange := gitFilesExchange(t)
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{layouttest.Uploads(layouttest.Space("dev"), "b.png"): "mine"})
	outside := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(outside, []byte("outside"), 0o666); err != nil {
		t.Fatal(err)
	}
	dir, link := filepath.Join(st.root, "dev"), filepath.Join(st.root, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if err := exchange(dir, link); err != nil {
		t.Fatal(err)
	}
	if err := exchange(dir, link); err != nil {
		t.Fatal(err)
	}
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		for !stop.Load() {
			_ = exchange(dir, link)
		}
	}()
	defer func() { stop.Store(true); <-done }()
	ctx, rel := context.Background(), layouttest.Uploads(layouttest.Space("dev"), "b.png")
	for end, looks := time.Now().Add(time.Second), 0; looks < 5000 && time.Now().Before(end); looks++ {
		if _, err := st.Files().Stat(ctx, rel); errors.Is(err, storage.ErrNotExist) {
			t.Fatalf("Stat: %v, after %d looks; want the file or an error that isn't ErrNotExist", err, looks)
		}
		f, err := st.Files().Open(ctx, rel)
		if f != nil {
			f.Close()
		}
		if errors.Is(err, storage.ErrNotExist) {
			t.Fatalf("Open: %v, after %d looks; want the file or an error that isn't ErrNotExist", err, looks)
		}
		if infos, err := st.Files().List(ctx, layouttest.Uploads(layouttest.Space("dev"))); err == nil && len(infos) != 1 {
			t.Fatalf("List: %v, after %d looks; want b.png or an error", infos, looks)
		}
	}
}
