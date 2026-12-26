package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// passwordRouteWiki: a wiki of alice (password alice-pw-1) and desk, an
// account several people share, its handler and its config file's path.
func passwordRouteWiki(t *testing.T) (*wiki.Wiki, http.Handler, string) {
	t.Helper()
	hash := people.HashPassword("alice-pw-1")
	wk, path := wikitest.ConfigWiki(t, "[user alice]\npassword = "+hash+"\n\n[user desk]\npassword = "+hash+"\nshared = yes\n")
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	return wk, web(wk).NewHandler(), path
}

// passwordRoutePeers: this machine (a proxy on it too) and another.
var passwordRoutePeers = []string{"127.0.0.1:50000", "192.0.2.1:50000"}

// passwordRoutePost posts the password form with cookie, from one client.
func passwordRoutePost(t *testing.T, h http.Handler, cookie *http.Cookie, current, password, again string) *httptest.ResponseRecorder {
	t.Helper()
	form := url.Values{"current": {current}, "password": {password}, "again": {again}}
	return sessionDo(h, cookie, "POST", "/password", formBodyKind, strings.NewReader(form.Encode()))
}

// Each refusal of POST /password says why and changes nothing: a shared
// account's before its password is looked at, a wrong current password
// (none, another user's), a new one too short, two that differ. Who sent
// it, from this machine or another, stays signed in.
func TestPasswordRouteRefusals(t *testing.T) {
	t.Parallel()
	wk, h, path := passwordRouteWiki(t)
	if w := passwordRoutePost(t, h, gateSession(t, wk, "desk"), "alice-pw-1", "new-pw-123", "new-pw-123"); w.Code != http.StatusForbidden ||
		!strings.Contains(w.Body.String(), "desk is an account several people sign in to") {
		t.Errorf("a shared account: %d", w.Code)
	}
	bob := people.HashPassword("bob-pw-123")
	wk.Store.Settings().Users["bob"] = &wiki.User{Name: "bob", PasswordHash: bob}
	alice, before := gateSession(t, wk, "alice"), wikitest.FileText(t, path)
	for _, c := range []struct{ current, password, again, said string }{
		{"wrong-pw-1", "new-pw-123", "new-pw-123", "Incorrect password: nothing was changed."},
		{"", "new-pw-123", "new-pw-123", "Incorrect password: nothing was changed."},
		{"bob-pw-123", "new-pw-123", "new-pw-123", "Incorrect password: nothing was changed."},
		{"alice-pw-1", "short", "short", "Choose a password of at least 8 characters."},
		{"alice-pw-1", "new-pw-123", "new-pw-124", "The new passwords differ."},
	} {
		for _, peer := range passwordRoutePeers {
			w := passwordRoutePost(t, gatesFrom(h, peer), alice, c.current, c.password, c.again)
			if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), c.said) || w.Header().Get("Set-Cookie") != "" {
				t.Errorf("%v from %s: %d", c, peer, w.Code)
			}
			if wikitest.FileText(t, path) != before {
				t.Errorf("%v from %s changed the settings", c, peer)
			}
			req := httptest.NewRequest("GET", "/password", nil)
			req.Host = "localhost"
			req.AddCookie(alice)
			w = httptest.NewRecorder()
			if h.ServeHTTP(w, req); w.Code != http.StatusOK {
				t.Errorf("%v from %s: alice's session ended: %d to %q", c, peer, w.Code, w.Header().Get("Location"))
			}
		}
	}
}

// A wrong current password counts like a wrong login: past five, even
// the right one waits (429) and nothing changes.
func TestPasswordRouteWrongCurrentIsThrottled(t *testing.T) {
	t.Parallel()
	for _, peer := range passwordRoutePeers {
		wk, h, path := passwordRouteWiki(t)
		h = gatesFrom(h, peer)
		alice, before := gateSession(t, wk, "alice"), wikitest.FileText(t, path)
		for i := range 5 {
			if w := passwordRoutePost(t, h, alice, "wrong-pw-1", "new-pw-123", "new-pw-123"); w.Code != http.StatusForbidden {
				t.Errorf("from %s, wrong password %d: %d", peer, i+1, w.Code)
			}
		}
		w := passwordRoutePost(t, h, alice, "alice-pw-1", "new-pw-123", "new-pw-123")
		if w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "Try again in") || wikitest.FileText(t, path) != before {
			t.Errorf("from %s, the right password after five wrong: %d", peer, w.Code)
		}
	}
}

// What the file says when the write is made decides, not the settings
// the request was checked against: a user gone from the file, or made
// shared there meanwhile, gets no password (409).
func TestPasswordRouteWriteChecksTheFile(t *testing.T) {
	t.Parallel()
	wk, h, path := passwordRouteWiki(t)
	hash := people.HashPassword("ghost-pw-1")
	wk.Store.Settings().Users["ghost"] = &wiki.User{Name: "ghost", PasswordHash: hash}
	w := passwordRoutePost(t, h, gateSession(t, wk, "ghost"), "ghost-pw-1", "new-pw-123", "new-pw-123")
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "there is no user ghost any more.") {
		t.Errorf("a user gone from the file: %d", w.Code)
	}
	wk.Store.Settings().Users["desk"].Shared = false // the file still says shared
	w = passwordRoutePost(t, h, gateSession(t, wk, "desk"), "alice-pw-1", "new-pw-123", "new-pw-123")
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "desk is an account several people sign in to") {
		t.Errorf("made shared meanwhile: %d", w.Code)
	}
	f, err := people.ReadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if f.User("ghost") != nil || !people.CheckPassword("alice-pw-1", f.User("desk").Values["password"].Value) {
		t.Error("a refused write changed the file")
	}
}

// A changed password goes to /password?done; the session that changed it
// goes on, as the same one, with the new password's stamp, and every other
// session of the old password is signed out.
func TestPasswordRouteChangeRestampsTheSession(t *testing.T) {
	t.Parallel()
	wk, h, _ := passwordRouteWiki(t)
	sv := web(wk)
	alice, other := gateSession(t, wk, "alice"), gateSession(t, wk, "alice")
	w := passwordRoutePost(t, h, alice, "alice-pw-1", "new-pw-123", "new-pw-123")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/password?done" {
		t.Fatalf("the change: %d to %q", w.Code, w.Header().Get("Location"))
	}
	renewed := setupCookie(w)
	if renewed == nil {
		t.Fatal("no session cookie with the change")
	}
	sessionOf := func(c *http.Cookie) (session, bool) {
		req := httptest.NewRequest("GET", "/", nil)
		req.AddCookie(c)
		user, ok, _, _ := sv.signedIn(wk.Store.Settings(), req)
		s, _ := sv.readSession(req)
		return s, ok && user == "alice"
	}
	before, _ := sessionOf(alice)
	after, ok := sessionOf(renewed)
	if !ok || after.ID != before.ID {
		t.Errorf("the changing session: signed in %v, same id %v", ok, after.ID == before.ID)
	}
	if _, ok := sessionOf(other); ok {
		t.Error("another session of the old password is still signed in")
	}
	if !people.CheckPassword("new-pw-123", wk.Store.Settings().Users["alice"].PasswordHash) {
		t.Error("the new password isn't in effect")
	}
}
