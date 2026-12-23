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
	// A raw store: the start's lock, taken before the folder is.
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	st.Cfg.Data += "/gone"
	err = st.TakeFolderLock()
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
	// A raw store: a new wiki's folder, before its first start.
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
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

// tempSymlinkedOut: st's .zone/tmp moved out of the wiki's folder, a
// symlink in its place pointing to where it went, which is returned.
func tempSymlinkedOut(t *testing.T, st *Store) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "tmp")
	if err := os.MkdirAll(st.StatePath("tmp"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(st.StatePath("tmp"), out); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, st.StatePath("tmp")); err != nil {
		t.Fatal(err)
	}
	return out
}

// A .zone/tmp that is a symlink is refused, and nothing it points to is
// taken: a first write's temp folder there, placed (plans/.git in place,
// off the list: reposCutBeforeListing), is neither listed nor removed,
// by the start nor by the key's next first write (listPlacedStores asks
// storeTempsThere before it reads .zone/tmp).
func TestStartRefusesTempSymlink(t *testing.T) {
	for _, by := range []string{"start", "first write"} {
		st := reposCutBeforeListing(t)
		out := tempSymlinkedOut(t, st)
		var err error
		if by == "start" {
			err = st.StartFolder(st.Settings())
		} else {
			_, err = firstWriteLand(t, st, "plans/q.md", "y\n")
		}
		if err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Errorf("%s: a .zone/tmp that is a symlink: %v, want refused", by, err)
		}
		es, err := os.ReadDir(out)
		if err != nil || len(es) != 1 || !strings.HasPrefix(es[0].Name(), storeTempName(repoByWrite, "plans")) {
			t.Errorf("%s: outside the wiki %v (%v), want plans' temp folder kept", by, es, err)
		}
		if _, listed := reposListOf(t, st)["plans"]; listed {
			t.Errorf("%s: plans listed by a temp folder outside the wiki", by)
		}
	}
}

// A first write that makes a store's repository refuses a .zone/tmp that
// is a symlink too (storeMadeIn asks storeTempsThere before it makes its
// temp folder there): nothing made outside the wiki, nothing listed.
func TestFirstWriteRefusesTempSymlink(t *testing.T) {
	st := firstWriteStore(t, true)
	out := tempSymlinkedOut(t, st)
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("a first write with a .zone/tmp that is a symlink: %v, want refused", err)
	}
	if es, err := os.ReadDir(out); err != nil || len(es) != 0 {
		t.Errorf("outside the wiki %v (%v), want nothing made", es, err)
	}
	if _, listed := reposListOf(t, st)["plans"]; listed {
		t.Error("plans listed")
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
