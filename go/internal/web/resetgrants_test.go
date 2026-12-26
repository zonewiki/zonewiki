package web

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/wiki"
)

// resetGrantsExchange: the access token the token route gives for a code
// of alice's, made with c's stamp, "" if none.
func resetGrantsExchange(t *testing.T, wk *wiki.Wiki, c access.AuthCode, after func()) string {
	t.Helper()
	sv := web(wk)
	cb := "https://client.example/cb"
	clientID := oauthClient{Name: "C", Redirects: []string{cb}}.id(sv)
	verifier := strings.Repeat("a", 43)
	sum := sha256.Sum256([]byte(verifier))
	c.User, c.Client, c.ClientHash, c.RedirectURI, c.RedirectHost = "alice", "C", people.HashToken(clientID), cb, "client.example"
	c.Challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	code := sv.newCode(c)
	after()
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "client_id": {clientID},
		"redirect_uri": {cb}, "code_verifier": {verifier}}.Encode()
	req := httptest.NewRequest("POST", "/oauth/token", strings.NewReader(form))
	req.Host = "localhost:5000"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	sv.NewHandler().ServeHTTP(w, req)
	var tokens struct {
		Access string `json:"access_token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &tokens)
	return tokens.Access
}

// A code allowed under the old password makes no connection once a new
// one is set (a reset link: whoever allowed it may have taken the account,
// and the reset's ending of the connections ran before the exchange).
func TestACodeOfAnOldPasswordMakesNoConnection(t *testing.T) {
	t.Parallel()
	wk := raceWiki(t)
	newPassword := change(t, wk, func(f *settingsfile.File) { f.Set("alice", "password", people.HashPassword("new-pw")) })
	stamp := web(wk).passwordStamp(wk.Store.Settings(), "alice")
	if tok := resetGrantsExchange(t, wk, access.AuthCode{Stamp: stamp}, newPassword); tok != "" {
		t.Error("a code of the old password made a connection")
	}
	stamp = web(wk).passwordStamp(wk.Store.Settings(), "alice")
	if tok := resetGrantsExchange(t, wk, access.AuthCode{Stamp: stamp}, func() {}); tok == "" {
		t.Error("a code of the password in effect made no connection")
	}
}

// The stamp is asked under the connections' lock: a new password set
// while the connection is written (here from the first clock call under
// ChangeGrants, once the set in effect holds it) makes none, where a check
// before the lock had seen the old one and let it through.
func TestACodeWhosePasswordChangesUnderTheLockMakesNoConnection(t *testing.T) {
	wk := raceWiki(t)
	// A connection in the file, so ReadGrants asks the clock under the lock.
	if _, _, err := wk.Access.NewGrant("bob", "B", people.HashToken("b"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	stamp := web(wk).passwordStamp(wk.Store.Settings(), "alice")
	newPassword := change(t, wk, func(f *settingsfile.File) { f.Set("alice", "password", people.HashPassword("new-pw")) })
	changed := make(chan struct{})
	var fired atomic.Bool
	wk.Store.Clock = func() time.Time {
		if strings.Contains(string(debug.Stack()), ").ChangeGrants(") && fired.CompareAndSwap(false, true) {
			go func() { defer close(changed); newPassword() }()
			// The reload ends gone users' connections under this lock after
			// it published the set: wait for the set, not for the reload.
			for deadline := time.Now().Add(10 * time.Second); web(wk).passwordStamp(wk.Store.Settings(), "alice") == stamp; {
				if time.Now().After(deadline) {
					t.Error("the new password never came")
					break
				}
				time.Sleep(time.Millisecond)
			}
		}
		return time.Now()
	}
	tok := resetGrantsExchange(t, wk, access.AuthCode{Stamp: stamp}, func() {})
	if !fired.Load() {
		t.Fatal("the lock's window was never reached")
	}
	<-changed
	if tok != "" {
		t.Error("a code of a password changed under the lock made a connection")
	}
}
