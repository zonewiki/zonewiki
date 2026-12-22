package store

import (
	"errors"
	"os"
	"runtime"
	"slices"
	"testing"
	"zonewiki/internal/storage"

	"golang.org/x/sys/unix"
)

// spaceEraseUnprivileged: f run on a thread without root's right to pass
// a folder's mode, so that a folder not writable refuses in the tools
// image too, where the tests run as root.
func spaceEraseUnprivileged(t *testing.T, f func()) {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	head := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var had [2]unix.CapUserData
	if err := unix.Capget(&head, &had[0]); err != nil {
		t.Fatal(err)
	}
	less := had
	less[0].Effective &^= 1<<unix.CAP_DAC_OVERRIDE | 1<<unix.CAP_DAC_READ_SEARCH
	if err := unix.Capset(&head, &less[0]); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := unix.Capset(&head, &had[0]); err != nil {
			t.Fatal(err)
		}
	}()
	f()
}

// A space's folder that can't be renamed as its parent isn't writable
// takes the deletion back.
func TestSpaceEraseTakenBackWhereNotWritable(t *testing.T) {
	st, _ := spaceEraseWiki(t)
	si := spaceEraseWritten(t, st, "dev", "")
	must(0, os.Chmod(st.Cfg.Data, 0o500))
	t.Cleanup(func() { _ = os.Chmod(st.Cfg.Data, 0o700) })
	var err error
	spaceEraseUnprivileged(t, func() { err = st.EraseSpaceStore(si.ID) })
	must(0, os.Chmod(st.Cfg.Data, 0o700))
	if !errors.Is(err, ErrEraseTakenBack) {
		t.Fatalf("answers %v, want taken back", err)
	}
	if open, err := st.OpenSpaceIntents(); err != nil || len(open) != 0 {
		t.Errorf("open %v, %v", open, err)
	}
	if err := spaceIntentLand(t, st, "dev/p.md"); err != nil {
		t.Errorf("a write in it: %v", err)
	}
}

// A folder that can't be all deleted keeps the intent; run again once it
// can, it goes.
func TestSpaceEraseBytesNotDeletable(t *testing.T) {
	st, outside := spaceEraseWiki(t)
	if _, err := firstWriteLand(t, st, "dev/sub/q.md", "# q\n"); err != nil {
		t.Fatal(err)
	}
	si := spaceEraseWritten(t, st, "dev", "")
	names, calls := spaceEraseCalls(st, si.ID)
	for _, name := range names[:slices.Index(names, "bytes")] {
		must(0, calls[name]())
	}
	sub := st.StatePath(sequencesFolder, si.ID, erasedSpaceDir, "sub")
	must(0, os.Chmod(sub, 0o500))
	t.Cleanup(func() { _ = os.Chmod(sub, 0o700) })
	var bytes, remove error
	spaceEraseUnprivileged(t, func() { bytes, remove = calls["bytes"](), calls["remove"]() })
	if bytes == nil || remove == nil || !spaceEraseThere(sub) {
		t.Errorf("deleting answers %v, removing the intent %v", bytes, remove)
	}
	if err := spaceIntentLand(t, st, "dev/p.md"); !errors.Is(err, storage.ErrSpaceErasing) {
		t.Errorf("a write in it answers %v", err)
	}
	must(0, os.Chmod(sub, 0o700))
	spaceEraseFinish(t, st, si.ID)
	spaceEraseAllGone(t, st, outside)
}
