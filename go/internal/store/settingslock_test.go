package store

import (
	"os"
	"testing"
	"time"
)

// The settings' lock handle reads the file, an absent one apart from one
// that can't be read: a change compares with what it read, and a file it
// can't read is no "none there" to write over.
func TestSettingsLockTextKeepsAbsentApartFromUnreadable(t *testing.T) {
	st := testStore(t, nil)
	h, err := st.LockSettings()
	if err != nil {
		t.Fatal(err)
	}
	defer h.Unlock()
	if err := os.Remove(st.ConfigPath()); err != nil {
		t.Fatal(err)
	}
	if text, there, err := h.Text(); err != nil || there || text != "" {
		t.Fatalf("absent: Text = %q, %v, %v, want none there and no error", text, there, err)
	}
	if err := os.WriteFile(st.ConfigPath(), []byte("noshare = x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if text, there, err := h.Text(); err != nil || !there || text != "noshare = x\n" {
		t.Fatalf("there: Text = %q, %v, %v", text, there, err)
	}
	if err := os.Chmod(st.ConfigPath(), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(st.ConfigPath(), 0o600) })
	if _, err := os.ReadFile(st.ConfigPath()); err == nil {
		t.Skip("the file can be read without permission (root with dac_override)")
	}
	if _, _, err := h.Text(); err == nil {
		t.Fatal("unreadable: Text gave no error")
	}
}

// Write puts the text in place, 0600, and gives the file as written, the
// one the reload then compares (LastStat); Remove takes it away.
func TestSettingsLockWriteGivesTheFileWritten(t *testing.T) {
	st := testStore(t, nil)
	h, err := st.LockSettings()
	if err != nil {
		t.Fatal(err)
	}
	defer h.Unlock()
	fi, err := h.Write("noshare = y\n")
	if err != nil || fi == nil {
		t.Fatalf("Write = %v, %v", fi, err)
	}
	now, err := os.Stat(st.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(fi, now) || fi.Size() != now.Size() || !fi.ModTime().Equal(now.ModTime()) {
		t.Fatal("Write's file info isn't the file on disk")
	}
	if now.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, want 0600", now.Mode().Perm())
	}
	if text, _, _ := h.Text(); text != "noshare = y\n" {
		t.Fatalf("Text after Write = %q", text)
	}
	if err := h.Remove(); err != nil {
		t.Fatal(err)
	}
	if _, there, err := h.Text(); there || err != nil {
		t.Fatalf("after Remove: there %v, %v", there, err)
	}
}

// A second holder waits while the first holds the lock, across its slow
// work between read and write, and then reads what the first wrote: a
// flock per open, so a second take in this process waits as another
// process's would.
func TestSettingsLockSecondHolderWaits(t *testing.T) {
	st := testStore(t, nil)
	first, err := st.LockSettings()
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan *SettingsLock, 1)
	go func() {
		h, err := st.LockSettings()
		if err != nil {
			t.Error(err)
		}
		got <- h
	}()
	select {
	case h := <-got:
		h.Unlock()
		first.Unlock()
		t.Fatal("a second LockSettings got the lock while the first held it")
	case <-time.After(150 * time.Millisecond): // the first's slow step
	}
	if _, err := first.Write("noshare = first\n"); err != nil {
		t.Fatal(err)
	}
	first.Unlock()
	second := <-got
	defer second.Unlock()
	if text, _, err := second.Text(); err != nil || text != "noshare = first\n" {
		t.Fatalf("the second holder read %q, %v, want the first's write", text, err)
	}
}
