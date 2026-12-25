package wikitest

import (
	"errors"
	"os"
	"testing"
	"time"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/wiki"
)

// SaveOverNext: the next change written to wk's settings file is saved over
// with the file's text from before it, as by an editor on the host, before
// Zonewiki takes it up. The func returned waits until that is done.
func SaveOverNext(t *testing.T, wk *wiki.Wiki) (done func()) {
	t.Helper()
	return WriteOverNext(t, wk, func(old, _ string) string { return old + "# a note\n" })
}

// WriteOverNext: SaveOverNext, the host's text made by host of the file's
// before the change (old) and with it (now).
func WriteOverNext(t *testing.T, wk *wiki.Wiki, host func(old, now string) string) (done func()) {
	t.Helper()
	path := wk.Store.ConfigPath()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	old, saved := string(b), make(chan error, 1)
	wk.Store.ReloadMu.Lock() // the change's look waits for it
	go func() {
		defer wk.Store.ReloadMu.Unlock()
		for end := time.Now().Add(time.Minute); ; time.Sleep(time.Millisecond) {
			if b, err := os.ReadFile(path); err != nil || string(b) != old {
				saved <- errors.Join(err, settingsfile.Write(path, host(old, string(b))))
				return
			}
			if time.Now().After(end) {
				saved <- errors.New("no change was written to the settings file")
				return
			}
		}
	}()
	return func() {
		t.Helper()
		if err := <-saved; err != nil {
			t.Fatal(err)
		}
	}
}
