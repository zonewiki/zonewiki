//go:build unix

package store

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
	"zonewiki/internal/plaintest"
)

// A second LockFolder of a folder whose lock is held is refused at once
// (ErrFolderTaken), not waited for; closing the first frees it, and the
// lock's file is closed in every process the server starts (git), so a
// git left running after a kill holds no lock.
func TestLockFolderRefusesASecondAndIsFreedByClose(t *testing.T) {
	plaintest.Alone(t) // a git another test starts holds the closed file until it runs
	dir := t.TempDir()
	f, err := LockFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, f.Fd(), syscall.F_GETFD, 0)
	if errno != 0 || flags&syscall.FD_CLOEXEC == 0 {
		t.Errorf("the lock's file isn't closed on exec: flags %#x, %v", flags, errno)
	}
	if g, err := LockFolder(dir); !errors.Is(err, ErrFolderTaken) || err.Error() != "another Zonewiki is running on this folder" {
		t.Errorf("a second lock of a held folder: %v, %v", g, err)
	}
	f.Close()
	g, err := LockFolder(dir)
	if err != nil {
		t.Fatalf("the lock after its holder closed it: %v", err)
	}
	g.Close()
}

// A folder that can't be opened is an error, but not ErrFolderTaken: the
// start goes on without the lock.
func TestLockFolderOfAMissingFolderIsNoRefusal(t *testing.T) {
	t.Parallel()
	if _, err := LockFolder(t.TempDir() + "/gone"); err == nil || errors.Is(err, ErrFolderTaken) {
		t.Errorf("a missing folder: %v", err)
	}
}

// TakeFolderLock keeps the lock on the store and, taken again by the same
// store (a test's second start), keeps the one it has; another store of
// the same folder is refused.
func TestTakeFolderLockKeepsItOnTheStore(t *testing.T) {
	t.Parallel()
	st := startedStore(t, nil)
	if err := st.TakeFolderLock(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.folderLock.Close() })
	if err := st.TakeFolderLock(); err != nil {
		t.Errorf("the same store again: %v", err)
	}
	other := startedStore(t, nil)
	other.Cfg = st.Cfg
	if err := other.TakeFolderLock(); !errors.Is(err, ErrFolderTaken) {
		t.Errorf("another store of the folder: %v", err)
	}
}

// TestLockFileNowRefusesWhileHeld: LockFileNow of a file whose lock
// another holds (LockFile, through another open) is refused at once
// with ErrLockTaken, not waited for; once that one unlocks, it takes the
// lock, and a LockFile beside it would wait.
func TestLockFileNowRefusesWhileHeld(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "adopt.lock")
	unlock, err := LockFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if u, err := LockFileNow(path); !errors.Is(err, ErrLockTaken) {
		if u != nil {
			u()
		}
		t.Errorf("LockFileNow of a held lock: %v, want ErrLockTaken", err)
	}
	unlock()
	u, err := LockFileNow(path)
	if err != nil {
		t.Fatalf("LockFileNow of a free lock: %v", err)
	}
	defer u()
	if _, err := LockFileNow(path); !errors.Is(err, ErrLockTaken) {
		t.Errorf("LockFileNow holds no lock: another take beside it: %v", err)
	}
}
