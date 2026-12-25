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
	"net/http"
	"os"
	"path/filepath"
	"time"
	"zonewiki/internal/oplog"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
)

func (sv *Server) signedOutPath() string { return sv.wk.Store.StatePath("signed-out") }

// readSignedOut reads the file: none is an empty list, an unreadable one
// an error, and so is a link that leads nowhere (a disk not mounted), the
// file or its folder.
func readSignedOut(path string) (map[string]time.Time, error) {
	until := map[string]time.Time{}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		_, file := os.Lstat(path)
		_, link := os.Readlink(filepath.Dir(path))
		_, folder := os.Stat(filepath.Dir(path))
		if errors.Is(file, os.ErrNotExist) && (link != nil || folder == nil) {
			return until, nil
		}
	}
	if err == nil {
		err = json.Unmarshal(b, &until)
	}
	if err == nil && until == nil {
		err = errors.New("null is no list")
	}
	for _, t := range until {
		if t.IsZero() && err == nil { // null, which JSON leaves as it was
			err = errors.New("a session without its time")
		}
	}
	if err != nil {
		return nil, err
	}
	return until, nil
}

// loadSignedOut reads the file once per data folder; the caller holds the
// lock. A failed read is never kept: the next ask reads again, and the
// sign-outs held meanwhile join what it finds. The log says why it fails
// once, and again when the reason is another.
func (sv *Server) loadSignedOut() error {
	so := &sv.signedOut
	if path := sv.signedOutPath(); so.path != path {
		so.path, so.until, so.held, so.said = path, nil, nil, ""
	}
	if so.until != nil {
		return nil
	}
	until, err := readSignedOut(so.path)
	if err != nil {
		if so.said != err.Error() {
			so.said = err.Error()
			oplog.Logf("%s can't be read, so no session is let in until it can be: %v",
				filepath.Base(store.StateDirIn(sv.wk.Store.Cfg.Data))+"/signed-out", err)
		}
		return err
	}
	joinSignedOut(until, so.held)
	so.until, so.held, so.said = until, nil, ""
	return nil
}

// joinSignedOut puts more's sessions into until, of one in both the later
// end.
func joinSignedOut(until, more map[string]time.Time) {
	for id, t := range more {
		if t.After(until[id]) {
			until[id] = t
		}
	}
}

// isSignedOut: the session with this id was signed out; an error while the
// file can't be read and so no one can say, unless it was signed out here
// meanwhile.
func (sv *Server) isSignedOut(id string) (bool, error) {
	sv.signedOut.Lock()
	defer sv.signedOut.Unlock()
	err := sv.loadSignedOut()
	list := sv.signedOut.until
	if err != nil {
		list = sv.signedOut.held
	}
	if until, found := list[id]; found && sv.wk.Store.Now().Before(until) {
		return true, nil
	}
	return false, err
}

// sessionUntold refuses a request whose session may have been signed out
// (signedIn's error): 503, the reason in the log alone (loadSignedOut).
func sessionUntold(w http.ResponseWriter) {
	http.Error(w, "Zonewiki can't tell just now which sessions were signed out, so it lets none in: see Zonewiki's log.",
		http.StatusServiceUnavailable)
}

// signOut ends the session with this id, wherever a cookie of it is: kept
// for a session's lifetime, after which every cookie of it issued until
// now has expired (and none was issued since: a signed-out one isn't
// renewed). Those past their time are dropped from the file. The file is
// read again first and merged in; while it can't be read, it is never
// written over: the sign-out holds in this process only (held, where the
// file was never read) and is reported as not written.
func (sv *Server) signOut(id string) error {
	sv.signedOut.Lock()
	defer sv.signedOut.Unlock()
	so := &sv.signedOut
	now := sv.wk.Store.Now()
	end := now.Add(sessionLifetime).UTC().Truncate(time.Second)
	err := sv.loadSignedOut()
	if err != nil {
		if so.held == nil {
			so.held = map[string]time.Time{}
		}
		so.held[id] = end
	} else {
		so.until[id] = end
		var disk map[string]time.Time
		disk, err = readSignedOut(so.path)
		joinSignedOut(so.until, disk)
	}
	if err != nil {
		return fmt.Errorf("%s unreadable, sign-out not written: %w", filepath.Base(so.path), err)
	}
	for old, t := range so.until {
		if !now.Before(t) {
			delete(so.until, old)
		}
	}
	if err := os.MkdirAll(filepath.Dir(so.path), 0o777); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(so.until, "", "  ")
	return settingsfile.Write(so.path, string(b)+"\n")
}
