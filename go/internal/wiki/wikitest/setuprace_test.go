package wikitest

import (
	"path/filepath"
	"testing"

	"zonewiki/internal/store"
)

// lockWaiter waits for path's lock, and lets it go.
func lockWaiter(t *testing.T, path string) {
	unlock, err := store.LockFile(path)
	if err != nil {
		t.Error(err)
		return
	}
	unlock()
}

// setupWaitIn sees a goroutine wait for a held lock in the function named,
// and says so where that one ended without waiting there.
func TestSetupWaitInSeesTheWaitOrTheEnd(t *testing.T) {
	path := filepath.Join(t.TempDir(), "zone.conf.lock")
	unlock := setupLock(t, path)
	done := make(chan struct{})
	go func() { defer close(done); lockWaiter(t, path) }()
	if !setupWaitIn("lockWaiter", done) {
		t.Error("the wait for the held lock wasn't seen")
	}
	if ended(done) {
		t.Error("the waiter ended with the lock held")
	}
	unlock()
	<-done
	if setupWaitIn("lockWaiter", done) {
		t.Error("a wait is seen after its end")
	}
}
