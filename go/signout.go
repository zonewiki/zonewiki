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
	"zonewiki/internal/wiki"
)

func (sv *Server) signedOutPath() string { return sv.wk.StatePath("signed-out") }

// loadSignedOut reads the file once per data folder; the caller holds the lock.
func (sv *Server) loadSignedOut() {
	path := sv.signedOutPath()
	if sv.wk.SignedOut.Until != nil && sv.wk.SignedOut.Path == path {
		return
	}
	sv.wk.SignedOut.Path, sv.wk.SignedOut.Until = path, map[string]time.Time{}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err == nil {
		err = json.Unmarshal(b, &sv.wk.SignedOut.Until)
	}
	if err != nil {
		// Unreadable: those sessions work again, which is said, not
		// a reason to refuse everyone.
		fmt.Fprintf(os.Stderr, "Zonewiki: %s: %v\n", filepath.Base(wiki.StateDirIn(sv.wk.Cfg.Data))+"/signed-out", err)
		sv.wk.SignedOut.Until = map[string]time.Time{}
	}
}

// isSignedOut: the session with this id was signed out.
func (sv *Server) isSignedOut(id string) bool {
	sv.wk.SignedOut.Lock()
	defer sv.wk.SignedOut.Unlock()
	sv.loadSignedOut()
	until, found := sv.wk.SignedOut.Until[id]
	return found && sv.wk.Now().Before(until)
}

// signOut ends the session with this id, wherever a cookie of it is: kept
// for a session's lifetime, after which every cookie of it issued until
// now has expired (and none was issued since: a signed-out one isn't
// renewed). Those past their time are dropped from the file.
func (sv *Server) signOut(id string) error {
	sv.wk.SignedOut.Lock()
	defer sv.wk.SignedOut.Unlock()
	sv.loadSignedOut()
	for old, until := range sv.wk.SignedOut.Until {
		if !sv.wk.Now().Before(until) {
			delete(sv.wk.SignedOut.Until, old)
		}
	}
	sv.wk.SignedOut.Until[id] = sv.wk.Now().Add(sessionLifetime).UTC().Truncate(time.Second)
	if err := os.MkdirAll(filepath.Dir(sv.wk.SignedOut.Path), 0o777); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(sv.wk.SignedOut.Until, "", "  ")
	return settingsfile.Write(sv.wk.SignedOut.Path, string(b)+"\n")
}
