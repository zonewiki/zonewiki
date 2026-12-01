// Signed-out sessions (docs/spec/security.md, Signing out): a session is a
// signed cookie, valid wherever a copy of it is, so signing out has to be
// remembered here. Zonewiki keeps the ids of the sessions signed out in
// .zone/signed-out (owner only, not committed: state, like the session
// key), each until no cookie of that session can still be valid.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
	"zonewiki/internal/settingsfile"
)

func (wk *Wiki) signedOutPath() string { return wk.statePath("signed-out") }

// loadSignedOut reads the file once per data folder; the caller holds the lock.
func (wk *Wiki) loadSignedOut() {
	path := wk.signedOutPath()
	if wk.signedOut.until != nil && wk.signedOut.path == path {
		return
	}
	wk.signedOut.path, wk.signedOut.until = path, map[string]time.Time{}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err == nil {
		err = json.Unmarshal(b, &wk.signedOut.until)
	}
	if err != nil {
		// Unreadable: those sessions work again, which is said, not
		// a reason to refuse everyone.
		fmt.Fprintf(os.Stderr, "Zonewiki: %s: %v\n", filepath.Base(stateDirIn(wk.cfg.Data))+"/signed-out", err)
		wk.signedOut.until = map[string]time.Time{}
	}
}

// isSignedOut: the session with this id was signed out.
func (wk *Wiki) isSignedOut(id string) bool {
	wk.signedOut.Lock()
	defer wk.signedOut.Unlock()
	wk.loadSignedOut()
	until, found := wk.signedOut.until[id]
	return found && wk.now().Before(until)
}

// signOut ends the session with this id, wherever a cookie of it is: kept
// for a session's lifetime, after which every cookie of it issued until
// now has expired (and none was issued since: a signed-out one isn't
// renewed). Those past their time are dropped from the file.
func (wk *Wiki) signOut(id string) error {
	wk.signedOut.Lock()
	defer wk.signedOut.Unlock()
	wk.loadSignedOut()
	for old, until := range wk.signedOut.until {
		if !wk.now().Before(until) {
			delete(wk.signedOut.until, old)
		}
	}
	wk.signedOut.until[id] = wk.now().Add(sessionLifetime).UTC().Truncate(time.Second)
	if err := os.MkdirAll(filepath.Dir(wk.signedOut.path), 0o777); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(wk.signedOut.until, "", "  ")
	return settingsfile.Write(wk.signedOut.path, string(b)+"\n")
}
