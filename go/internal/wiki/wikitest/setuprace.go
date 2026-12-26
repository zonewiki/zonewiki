// The races the first-run page's tests stage (go/internal/web/gates_test.go):
// changes of the settings file between a form's read and its writes.

package wikitest

import (
	"errors"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"zonewiki/internal/plaintest"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// SetupFileRace: do runs with the settings file's lock held; once do waits
// for it in saveConfig (it has read the file), move runs and the lock is
// let go. Returns once do returned. It looks at every goroutine of the
// process, so two at once would take each other's for their own (Alone).
func SetupFileRace(t *testing.T, wk *wiki.Wiki, do, move func()) {
	t.Helper()
	plaintest.Alone(t)
	unlock := setupLock(t, wk.Store.ConfigPath()+".lock")
	done := make(chan struct{})
	go func() { defer close(done); do() }()
	if !setupWaitIn("saveConfig", done) {
		unlock()
		t.Fatal("the change never waited for a file's lock in saveConfig")
	}
	move()
	unlock()
	<-done
}

// SetupReloadRace: do's change of the settings file is written (the file
// holds wrote), and move changes the file again before do's own reload
// reads it. Returns once do returned.
func SetupReloadRace(t *testing.T, wk *wiki.Wiki, wrote string, do func(), move func() error) {
	t.Helper()
	moved := errors.New("the change was never in the file")
	returned, looked := make(chan struct{}), make(chan struct{})
	SetupFileRace(t, wk, func() { defer close(returned); do() }, func() {
		wk.Store.ReloadMu.Lock() // do has read the file; its reload waits here once it has written
		go func() {
			defer close(looked)
			defer wk.Store.ReloadMu.Unlock()
			for ; !ended(returned); time.Sleep(time.Millisecond) {
				if b, _ := os.ReadFile(wk.Store.ConfigPath()); strings.Contains(string(b), wrote) {
					moved = move()
					return
				}
			}
		}()
	})
	<-looked
	if moved != nil {
		t.Fatal(moved)
	}
}

func setupLock(t *testing.T, path string) func() {
	t.Helper()
	unlock, err := store.LockFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return unlock
}

// setupWaitIn: waits until a goroutine waits for a file lock in fn; false
// where done came first. It has no time limit, which a slow machine would
// run into, and looks seldom: each look stops every goroutine for a moment.
func setupWaitIn(fn string, done chan struct{}) bool {
	for ; !waitsForALockIn(fn); time.Sleep(20 * time.Millisecond) {
		if ended(done) {
			return false
		}
	}
	return true
}

// ended: done is closed.
func ended(done chan struct{}) bool {
	select {
	case <-done:
		return true
	default:
		return false
	}
}

// waitsForALockIn: a goroutine waits for a file lock in fn (store.LockFile
// and the settings lock both wait in lockFile).
func waitsForALockIn(fn string) bool {
	buf := make([]byte, 1<<20)
	for _, g := range strings.Split(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
		if strings.Contains(g, "store.lockFile(") && strings.Contains(g, "."+fn+"(") {
			return true
		}
	}
	return false
}
