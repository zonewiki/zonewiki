// The races the first-run page's tests stage (go/internal/web/gates_test.go):
// another request's reload, and another change of the settings file.

package wikitest

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// SetupReloadRefused: the race the first-run page's tests need: do runs
// with the reload held (ReloadMu); once written says its change is in the
// settings file, the file is taken as another request's reload would take
// it and refused with refusal, then the reload is let go. Returns once do
// returned.
func SetupReloadRefused(t *testing.T, wk *wiki.Wiki, do func(), written func() bool, refusal error) {
	t.Helper()
	wk.ReloadMu.Lock()
	done := make(chan struct{})
	go func() { defer close(done); do() }()
	for start := time.Now(); !written(); time.Sleep(5 * time.Millisecond) {
		if time.Since(start) > 10*time.Second {
			wk.ReloadMu.Unlock()
			<-done
			t.Fatal("the change never reached the settings file")
		}
	}
	wk.LastLook = time.Time{}
	if s, _, err := wk.TakeSettings(); s == nil {
		t.Errorf("another look took nothing: %v", err)
	}
	wk.SettingsFailed(refusal)
	wk.ReloadMu.Unlock()
	<-done
}

// SetupFileMoved: the other race the first-run page's tests need: do runs
// with the settings file's lock held; once do waits for it (it has read
// the file and runs its write), move changes the file, then the lock is
// let go. Returns once do returned.
func SetupFileMoved(t *testing.T, wk *wiki.Wiki, do, move func()) {
	t.Helper()
	unlock, err := store.LockFile(wk.ConfigPath() + ".lock")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); do() }()
	for start := time.Now(); !waitsInSaveConfig(); time.Sleep(5 * time.Millisecond) {
		if time.Since(start) > 10*time.Second {
			unlock()
			<-done
			t.Fatal("the change never reached the settings file's lock")
		}
	}
	move()
	unlock()
	<-done
}

// waitsInSaveConfig: a goroutine waits in saveConfig for the settings
// file's lock.
func waitsInSaveConfig() bool {
	buf := make([]byte, 1<<20)
	stacks := string(buf[:runtime.Stack(buf, true)])
	return strings.Contains(stacks, "store.LockFile") && strings.Contains(stacks, "saveConfig")
}
