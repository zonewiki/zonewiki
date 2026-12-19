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

// passwordRoutePost posts the password form with cookie, from one client.
func passwordRoutePost(t *testing.T, h http.Handler, cookie *http.Cookie, current, password, again string) *httptest.ResponseRecorder {
	t.Helper()
	form := url.Values{"current": {current}, "password": {password}, "again": {again}}
	req := httptest.NewRequest("POST", "/password", strings.NewReader(form.Encode()))
	req.Host = "localhost"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

// passwordRouteKept: alice's password in the file at path is still alice-pw-1.
func passwordRouteKept(t *testing.T, path string) bool {
	t.Helper()
	f, err := people.ReadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return people.CheckPassword("alice-pw-1", f.User("alice").Values["password"].Value)
}

// Each refusal of POST /password says why and changes nothing: a shared
// account's before its password is looked at, a wrong current password,
// a new one too short, two that differ.
func TestPasswordRouteRefusals(t *testing.T) {
	wk, h, path := passwordRouteWiki(t)
	if w := passwordRoutePost(t, h, gateSession(t, wk, "desk"), "alice-pw-1", "new-pw-123", "new-pw-123"); w.Code != http.StatusForbidden ||
		!strings.Contains(w.Body.String(), "desk is an account several people sign in to") {
		t.Errorf("a shared account: %d", w.Code)
	}
	alice := gateSession(t, wk, "alice")
	for _, c := range []struct{ current, password, again, said string }{
		{"wrong-pw-1", "new-pw-123", "new-pw-123", "Incorrect password: nothing was changed."},
		{"alice-pw-1", "short", "short", "Choose a password of at least 8 characters."},
		{"alice-pw-1", "new-pw-123", "new-pw-124", "The new passwords differ."},
	} {
		w := passwordRoutePost(t, h, alice, c.current, c.password, c.again)
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), c.said) || w.Header().Get("Set-Cookie") != "" {
			t.Errorf("%v: %d", c, w.Code)
		}
	}
	if !passwordRouteKept(t, path) {
		t.Error("a refused form changed the password")
	}
}

// A wrong current password counts like a wrong login: past five, even
// the right one waits (429) and nothing changes.
func TestPasswordRouteWrongCurrentIsThrottled(t *testing.T) {
	wk, h, path := passwordRouteWiki(t)
	alice := gateSession(t, wk, "alice")
	for range 5 {
		passwordRoutePost(t, h, alice, "wrong-pw-1", "new-pw-123", "new-pw-123")
	}
	w := passwordRoutePost(t, h, alice, "alice-pw-1", "new-pw-123", "new-pw-123")
	if w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "Try again in") || !passwordRouteKept(t, path) {
		t.Errorf("the right password after five wrong: %d", w.Code)
	}
}

// What the file says when the write is made decides, not the settings
// the request was checked against: a user gone from the file, or made
// shared there meanwhile, gets no password (409).
func TestPasswordRouteWriteChecksTheFile(t *testing.T) {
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
		user, ok, _ := sv.signedIn(wk.Store.LatestSettings(), req)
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
	if !people.CheckPassword("new-pw-123", wk.Store.LatestSettings().Users["alice"].PasswordHash) {
		t.Error("the new password isn't in effect")
	}
}
