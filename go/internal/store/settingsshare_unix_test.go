//go:build unix

package store

import (
	"testing"
	"time"
)

// The spaces' writers share the settings lock (ShareSettings): two run
// beside each other, and the exclusive holder (a change of the settings
// file: LockSettings) waits for both; a shared take waits for it in turn.
func TestShareSettingsWaitsOnlyForLockSettings(t *testing.T) {
	st := startedStore(t, nil)
	first, err := st.ShareSettings()
	if err != nil {
		t.Fatal(err)
	}
	second, err := st.ShareSettings()
	if err != nil {
		t.Fatal(err)
	}
	took := make(chan *SettingsLock)
	go func() {
		h, err := st.LockSettings()
		if err != nil {
			t.Error(err)
		}
		took <- h
	}()
	first()
	select {
	case <-took:
		t.Fatal("LockSettings taken while a shared holder is left")
	case <-time.After(50 * time.Millisecond):
	}
	second()
	h := <-took
	shared := make(chan func())
	go func() {
		unlock, err := st.ShareSettings()
		if err != nil {
			t.Error(err)
		}
		shared <- unlock
	}()
	select {
	case <-shared:
		t.Fatal("ShareSettings taken under LockSettings")
	case <-time.After(50 * time.Millisecond):
	}
	h.Unlock()
	(<-shared)()
}
