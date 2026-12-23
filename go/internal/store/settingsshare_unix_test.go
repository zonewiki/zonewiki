//go:build unix

package store

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// The spaces' writers share the settings lock (ShareSettings): two run
// beside each other, and the exclusive holder (a change of the settings
// file: LockSettings) waits for both; a shared take waits for it in turn.
// No format holds it, so none says it waits (FormatHeld).
func TestShareSettingsWaitsOnlyForLockSettings(t *testing.T) {
	st := startedStore(t, nil)
	var said atomic.Int32
	st.FormatHeld = func() { said.Add(1) }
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
	if said.Load() != 0 {
		t.Errorf("said it waits for a format %d times, with no format", said.Load())
	}
}

// A format's hold (LockSettingsForFormat) is told apart: a take that
// waits for it says so once (FormatHeld), and it lets go of both locks.
// The take refuses once it has the lock (errFormatRan): what its command
// checked before may be of the layout before the format.
func TestFormatHeldSaidOnlyForAFormat(t *testing.T) {
	st := startedStore(t, nil)
	var said atomic.Int32
	st.FormatHeld = func() { said.Add(1) }
	h, err := st.LockSettingsForFormat()
	if err != nil {
		t.Fatal(err)
	}
	shared := make(chan error)
	go func() {
		unlock, err := st.ShareSettings()
		if err == nil {
			unlock()
		}
		shared <- err
	}()
	for deadline := time.Now().Add(10 * time.Second); said.Load() < 1; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			h.Unlock()
			t.Fatal("never said it waits for the format")
		}
	}
	h.Unlock()
	if err := <-shared; !errors.Is(err, errFormatRan) {
		t.Errorf("the take that waited for a format: %v, want errFormatRan", err)
	}
	if said.Load() != 1 {
		t.Errorf("said %d times, want once", said.Load())
	}
	if lockHeld(st.StatePath(formatLockName)) {
		t.Error("the format's lock is held after Unlock")
	}
}

// A settings command that waits behind another holder, while a format
// begins, holds the lock and lets it go, refuses once it has the lock
// (errFormatRan), though it never saw the format hold it: the format's
// lock file's time tells it. One that waits with no format meanwhile
// takes it.
func TestSettingsLockRefusesAfterAFormatBegan(t *testing.T) {
	st := startedStore(t, nil)
	st.FormatHeld = func() {}
	other := &Store{Cfg: st.Cfg} // another process's hold: without FormatHeld
	for _, format := range []bool{false, true} {
		h, err := other.LockSettings()
		if err != nil {
			t.Fatal(err)
		}
		took := make(chan error)
		go func() {
			h, err := st.LockSettings()
			if err == nil {
				h.Unlock()
			}
			took <- err
		}()
		time.Sleep(50 * time.Millisecond) // it waits behind other's hold
		formatTook := make(chan *SettingsLock)
		if format {
			go func() {
				f, err := other.LockSettingsForFormat()
				if err != nil {
					t.Error(err)
				}
				formatTook <- f
			}()
			for deadline := time.Now().Add(10 * time.Second); !lockHeld(st.StatePath(formatLockName)); time.Sleep(5 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("the format never took its lock")
				}
			}
		}
		h.Unlock()
		if format {
			(<-formatTook).Unlock()
		}
		err = <-took
		switch {
		case format && !errors.Is(err, errFormatRan):
			t.Errorf("after a format: %v, want errFormatRan", err)
		case !format && err != nil:
			t.Errorf("no format: %v", err)
		}
	}
}
