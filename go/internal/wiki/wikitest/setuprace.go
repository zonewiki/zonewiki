// The races the first-run page's tests stage (go/internal/web/gates_test.go):
// changes of the settings file between a form's read and its writes.

package wikitest

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"zonewiki/internal/people"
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

// SetupNoshareMoved: do's change of the settings file is written, and its
// naming's noshare write (noshareInFile) finds the file changed by move,
// made while that write waits for the file's lock. The main space's file's
// lock, which the naming takes between the two (WriteMainSpaceUntaken; its
// file removed first, so it is written), holds do there; then the task
// files' lock, which its next step takes (FileInGeneral), holds it while
// the settings file's lock is taken again, once do let go of its shared
// hold. Returns once do returned.
func SetupNoshareMoved(t *testing.T, wk *wiki.Wiki, do, move func()) {
	t.Helper()
	unlockConfig := setupLock(t, wk.Store.ConfigPath()+".lock")
	spaces := filepath.Join(filepath.Dir(wk.Store.ConfigPath()), people.SpaceFilesDir)
	if err := os.MkdirAll(spaces, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(spaces, "main")); err != nil && !os.IsNotExist(err) {
		t.Fatal(err) // unread before the naming; gone, the naming writes it, under its lock
	}
	unlockMain := setupLock(t, filepath.Join(spaces, ".main.lock"))
	done := make(chan struct{})
	go func() { defer close(done); do() }()
	both := func() { unlockConfig(); unlockMain() }
	setupWaitIn(t, "saveConfig", both, done)
	unlockConfig()
	setupWaitIn(t, "WriteMainSpaceUntaken", unlockMain, done)
	// The naming holds the settings lock shared there (ShareSettings,
	// under the main space's file's lock). Its next step, FileInGeneral,
	// takes the task files' lock: held here, it stops the naming after
	// its shared hold ends and before noshareInFile, while the settings
	// lock is taken again (which waits for that shared hold to end).
	// This test's order (task files, then settings) is the reverse of
	// production's (settings shared, then task files): safe here, where
	// nothing else runs, but never reuse it beside a Make private or End
	// space, which would hang.
	wk.Access.TaskFiles.Lock()
	unlockMain()
	unlockConfig = setupLock(t, wk.Store.ConfigPath()+".lock")
	wk.Access.TaskFiles.Unlock()
	setupWaitIn(t, "noshareInFile", unlockConfig, done)
	move()
	unlockConfig()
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
