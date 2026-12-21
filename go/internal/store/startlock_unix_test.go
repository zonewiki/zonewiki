//go:build unix

package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// The start's lock (TakeFolderLock): where it can't be had for any
// reason but a system without file locks, it is refused, never "go on
// without it" (F14): zonewiki format and a second Zonewiki rely on it.
// A folder that can't be opened is such a reason. Where locking is
// unsupported (ENOTSUP, ENOSYS), the start goes on without it, logged.
func TestStartLockErrorRefuses(t *testing.T) {
	st := testStore(t, nil)
	st.Cfg.Data += "/gone"
	err := st.TakeFolderLock()
	if err == nil || errors.Is(err, ErrFolderTaken) || !strings.Contains(err.Error(), "start again") {
		t.Errorf("a lock that can't be had: %v, want refused", err)
	}
	if st.folderLock != nil {
		t.Error("a lock kept on the store")
	}
	for _, e := range []error{syscall.ENOTSUP, syscall.ENOSYS, fmt.Errorf("flock: %w", syscall.EOPNOTSUPP)} {
		var said error
		log := finishStderr(t, func() { said = folderLockErr(e) })
		if said != nil || !strings.Contains(log, "without it") {
			t.Errorf("%v: %v, log %q; want nil and a log line", e, said, log)
		}
	}
	if err := folderLockErr(ErrFolderTaken); !errors.Is(err, ErrFolderTaken) {
		t.Errorf("taken: %v", err)
	}
}

// A wiki's folder that can be written but not listed (mode 0333) and
// has no format file is refused by the new wiki's check, before the
// start writes the format file: what it holds can't be seen.
func TestStartRefusesUnlistableNewWiki(t *testing.T) {
	st := testStore(t, nil)
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, "notes.md"), []byte("# n\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(st.Cfg.Data, 0o333); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(st.Cfg.Data, 0o777) })
	if _, err := os.ReadDir(st.Cfg.Data); err == nil {
		t.Skip("this user lists any folder (root with its capabilities)")
	}
	if err := st.NewWikiError(); err == nil || !strings.Contains(err.Error(), "can't be listed") {
		t.Errorf("an unlistable folder: %v, want refused", err)
	}
}

// A .zone/tmp that is a symlink is refused by the start's sweep of
// cut-off stores, and nothing it points to is taken.
func TestStartRefusesTempSymlink(t *testing.T) {
	st, err := startFolderStore(t, "4\n", "main/.git")
	if err != nil {
		t.Fatal(err)
	}
	withUsers(t, st, "alice")
	out := t.TempDir()
	if err := os.MkdirAll(filepath.Join(out, "store-1"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, st.StatePath("tmp")); err != nil {
		t.Fatal(err)
	}
	if err := st.StartFolder(st.Settings()); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("a .zone/tmp that is a symlink: %v, want refused", err)
	}
	if _, err := os.Lstat(filepath.Join(out, "store-1")); err != nil {
		t.Errorf("store-1 outside .zone/tmp: %v, want kept", err)
	}
}

// A .zone/tmp that is a regular file is refused at the start, and kept.
func TestStartRefusesTempFile(t *testing.T) {
	st, err := startFolderStore(t, "4\n", "main/.git")
	if err != nil {
		t.Fatal(err)
	}
	withUsers(t, st, "alice")
	if err := os.WriteFile(st.StatePath("tmp"), []byte("x\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := st.StartFolder(st.Settings()); err == nil || !strings.Contains(err.Error(), "isn't a folder") {
		t.Errorf("a .zone/tmp that is a file: %v, want refused", err)
	}
	if fi, err := os.Lstat(st.StatePath("tmp")); err != nil || !fi.Mode().IsRegular() {
		t.Errorf(".zone/tmp after the refusal: %v, want the file kept", err)
	}
}
