// Signed-out sessions (docs/spec/security.md, Signing out): a session is a
// signed cookie, valid wherever a copy of it is, so signing out has to be
// remembered here. Zonewiki keeps the ids of the sessions signed out in
// .zone/signed-out (owner only, not committed: state, like the session
// key), each until no cookie of that session can still be valid.

package web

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

// readSignedOut reads the file: none is an empty list, an unreadable one
// an error.
func readSignedOut(path string) (map[string]time.Time, error) {
	until := map[string]time.Time{}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return until, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &until)
	}
	if err == nil && until == nil {
		err = errors.New("null is no list")
	}
	if err != nil {
		return nil, err
	}
	return until, nil
}

// loadSignedOut reads the file once per data folder; the caller holds the lock.
func (sv *Server) loadSignedOut() {
	path := sv.signedOutPath()
	if sv.wk.SignedOut.Until != nil && sv.wk.SignedOut.Path == path {
		return
	}
	until, err := readSignedOut(path)
	if err != nil {
		// Unreadable: those sessions work again, which is said, not
		// a reason to refuse everyone.
		fmt.Fprintf(os.Stderr, "Zonewiki: %s: %v\n", filepath.Base(wiki.StateDirIn(sv.wk.Cfg.Data))+"/signed-out", err)
		until = map[string]time.Time{}
	}
	sv.wk.SignedOut.Path, sv.wk.SignedOut.Until = path, until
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
// renewed). Those past their time are dropped from the file. The file is
// read again first and merged in, so that a list emptied by a failed load
// is never written over it; while it can't be read, the sign-out holds in
// this process only and is reported as not written.
func (sv *Server) signOut(id string) error {
	sv.wk.SignedOut.Lock()
	defer sv.wk.SignedOut.Unlock()
	sv.loadSignedOut()
	until := sv.wk.SignedOut.Until
	until[id] = sv.wk.Now().Add(sessionLifetime).UTC().Truncate(time.Second)
	disk, err := readSignedOut(sv.wk.SignedOut.Path)
	if err != nil {
		return fmt.Errorf("%s unreadable, sign-out not written: %w", filepath.Base(sv.wk.SignedOut.Path), err)
	}
	for k, t := range disk {
		if t.After(until[k]) {
			until[k] = t
		}
	}
	for old, t := range until {
		if !sv.wk.Now().Before(t) {
			delete(until, old)
		}
	}
	if err := os.MkdirAll(filepath.Dir(sv.wk.SignedOut.Path), 0o777); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(until, "", "  ")
	return settingsfile.Write(sv.wk.SignedOut.Path, string(b)+"\n")
}
