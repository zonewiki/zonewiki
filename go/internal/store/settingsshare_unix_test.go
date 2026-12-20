//go:build unix

package store

import (
	"sync/atomic"
	"testing"
	"time"
)

// The spaces' writers share the settings lock (ShareSettings): two run
// beside each other, and the exclusive holder (a change of the settings
// file, a format: LockSettings) waits for both, saying so once
// (SettingsHeld); a shared take waits for it in turn.
func TestShareSettingsWaitsOnlyForLockSettings(t *testing.T) {
	st := testStore(t, nil)
	var said atomic.Int32
	st.SettingsHeld = func() { said.Add(1) }
	first, err := st.ShareSettings()
	if err != nil {
		t.Fatal(err)
	}
	second, err := st.ShareSettings()
	if err != nil {
		t.Fatal(err)
	}
	if said.Load() != 0 {
		t.Fatalf("a shared take beside another said it waited: %d", said.Load())
	}
	took := make(chan *SettingsLock)
	go func() {
		h, err := st.LockSettings()
		if err != nil {
			t.Error(err)
		}
		took <- h
	}()
	waitSettingsSaid(t, &said, 1)
	first()
	select {
	case <-took:
		t.Fatal("LockSettings taken while a shared holder is left")
	case <-time.After(50 * time.Millisecond):
	}
	second()
	h := <-took
	if said.Load() != 1 {
		t.Fatalf("said %d times, want once", said.Load())
	}
	shared := make(chan func())
	go func() {
		unlock, err := st.ShareSettings()
		if err != nil {
			t.Error(err)
		}
		shared <- unlock
	}()
	waitSettingsSaid(t, &said, 2)
	select {
	case <-shared:
		t.Fatal("ShareSettings taken under LockSettings")
	case <-time.After(50 * time.Millisecond):
	}
	h.Unlock()
	(<-shared)()
}

// waitSettingsSaid: until SettingsHeld was called n times, or a test's
// patience is up.
func waitSettingsSaid(t *testing.T, said *atomic.Int32, n int32) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); said.Load() < n; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("SettingsHeld called %d times, want %d", said.Load(), n)
		}
	}
}
