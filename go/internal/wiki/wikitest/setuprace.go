// The races the first-run page's tests stage (go/internal/web/gates_test.go):
// changes of the settings file between a form's read and its writes.

package wikitest

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// SetupFileRace: do runs with the settings file's lock held; once do waits
// for it in saveConfig (it has read the file), move runs and the lock is
// let go. Returns once do returned.
func SetupFileRace(t *testing.T, wk *wiki.Wiki, do, move func()) {
	t.Helper()
	unlock := setupLock(t, wk.Store.ConfigPath()+".lock")
	done := make(chan struct{})
	go func() { defer close(done); do() }()
	setupWaitIn(t, "saveConfig", unlock, done)
	move()
	unlock()
	<-done
}

func setupLock(t *testing.T, path string) func() {
	t.Helper()
	unlock, err := store.LockFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return unlock
}

// setupWaitIn: waits until a goroutine waits for a file lock in fn; past
// 10 seconds, lets go (unlock), waits for done and fails.
func setupWaitIn(t *testing.T, fn string, unlock func(), done chan struct{}) {
	t.Helper()
	for start := time.Now(); !waitsForALockIn(fn); time.Sleep(time.Millisecond) {
		if time.Since(start) > 10*time.Second {
			unlock()
			<-done
			t.Fatalf("the change never waited for a file's lock in %s", fn)
		}
	}
}

// waitsForALockIn: a goroutine waits for a file lock in fn (store.LockFile
// and the settings lock both wait in lockFileSaid).
func waitsForALockIn(fn string) bool {
	buf := make([]byte, 1<<20)
	for _, g := range strings.Split(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
		if strings.Contains(g, "store.lockFileSaid") && strings.Contains(g, "."+fn+"(") {
			return true
		}
	}
	return false
}
