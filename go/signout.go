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

func (sv *server) signedOutPath() string { return sv.wk.statePath("signed-out") }

// loadSignedOut reads the file once per data folder; the caller holds the lock.
func (sv *server) loadSignedOut() {
	path := sv.signedOutPath()
	if sv.wk.signedOut.until != nil && sv.wk.signedOut.path == path {
		return
	}
	sv.wk.signedOut.path, sv.wk.signedOut.until = path, map[string]time.Time{}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err == nil {
		err = json.Unmarshal(b, &sv.wk.signedOut.until)
	}
	if err != nil {
		// Unreadable: those sessions work again, which is said, not
		// a reason to refuse everyone.
		fmt.Fprintf(os.Stderr, "Zonewiki: %s: %v\n", filepath.Base(stateDirIn(sv.wk.cfg.Data))+"/signed-out", err)
		sv.wk.signedOut.until = map[string]time.Time{}
	}
}

// isSignedOut: the session with this id was signed out.
func (sv *server) isSignedOut(id string) bool {
	sv.wk.signedOut.Lock()
	defer sv.wk.signedOut.Unlock()
	sv.loadSignedOut()
	until, found := sv.wk.signedOut.until[id]
	return found && sv.wk.now().Before(until)
}

// signOut ends the session with this id, wherever a cookie of it is: kept
// for a session's lifetime, after which every cookie of it issued until
// now has expired (and none was issued since: a signed-out one isn't
// renewed). Those past their time are dropped from the file.
func (sv *server) signOut(id string) error {
	sv.wk.signedOut.Lock()
	defer sv.wk.signedOut.Unlock()
	sv.loadSignedOut()
	for old, until := range sv.wk.signedOut.until {
		if !sv.wk.now().Before(until) {
			delete(sv.wk.signedOut.until, old)
		}
	}
	sv.wk.signedOut.until[id] = sv.wk.now().Add(sessionLifetime).UTC().Truncate(time.Second)
	if err := os.MkdirAll(filepath.Dir(sv.wk.signedOut.path), 0o777); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(sv.wk.signedOut.until, "", "  ")
	return settingsfile.Write(sv.wk.signedOut.path, string(b)+"\n")
}
