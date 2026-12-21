//go:build unix

package store

import (
	"errors"
	"fmt"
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
