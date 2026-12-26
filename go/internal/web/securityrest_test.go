package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki/wikitest"
)

// A response with a policy of its own (an SVG upload's) keeps it and gets
// frame-ancestors added, 'none' or, marked framable by Zonewiki, 'self':
// no response is framed by another site. One that says frame-ancestors
// already keeps its own word.
func TestAResponsesOwnPolicyGetsFrameAncestors(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWiki(t, "")
	sv := web(wk)
	for _, c := range []struct {
		frameable      bool
		csp, want, xfo string
	}{
		{false, "default-src 'none'", "default-src 'none'; frame-ancestors 'none'", "DENY"},
		{true, "default-src 'none'", "default-src 'none'; frame-ancestors 'self'", "SAMEORIGIN"},
		{false, "default-src 'none'; frame-ancestors 'self'", "default-src 'none'; frame-ancestors 'self'", "DENY"},
	} {
		h := http.Header{}
		h.Set("Content-Security-Policy", c.csp)
		if c.frameable {
			frameableBySelf(h)
		}
		sv.contentPolicy(h)
		if got := h.Get("Content-Security-Policy"); got != c.want || h.Get("X-Frame-Options") != c.xfo {
			t.Errorf("%v: %q, X-Frame-Options %q", c, got, h.Get("X-Frame-Options"))
		}
	}
}

// The hosts external-content names may give a page's pictures, media and
// frames, nothing else: no script, no style, no connection.
func TestAPagesPolicyNamesTheExternalHosts(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWiki(t, "")
	s := wk.Store.Settings()
	s.External = []string{"https://img.example.org", "https://video.example.org"}
	csp := pageCSP(s)
	seen := map[string]bool{}
	for _, directive := range strings.Split(csp, "; ") {
		name, _, _ := strings.Cut(directive, " ")
		named := strings.Contains(directive, " https://img.example.org https://video.example.org")
		if want := name == "img-src" || name == "media-src" || name == "frame-src"; named != want {
			t.Errorf("%s names the external hosts: %v", name, named)
		}
		seen[name] = named
	}
	for _, name := range []string{"img-src", "media-src", "frame-src"} {
		if !seen[name] {
			t.Errorf("%s missing or without the external hosts: %q", name, csp)
		}
	}
}

// An empty entry in X-Forwarded-For (a trailing comma, two in a row) is
// skipped: the client is the last address a proxy added, not the proxy.
func TestClientKeySkipsAnEmptyForwardedEntry(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWiki(t, "")
	for _, forwarded := range []string{"203.0.113.9, ", "203.0.113.9,,", "6.6.6.6, 203.0.113.9 , ,"} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("X-Forwarded-For", forwarded)
		if got := web(wk).clientKey(r); got != "203.0.113.9" {
			t.Errorf("%q: %q", forwarded, got)
		}
	}
}

// A login by a user's confirmed address counts against the user's name:
// five wrong by the address, and the right password by the name waits.
// An address no user has confirmed is "?", as a made-up name.
func TestALoginByAddressSharesTheNamesCount(t *testing.T) {
	t.Parallel()
	hash := people.HashPassword("alice-pw-1")
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+hash+"\nemail = alice@example.org\n\n"+
		"[user bob]\npassword = "+hash+"\nemail-pending = bob@example.org\n")
	for addr, want := range map[string]string{"Alice@Example.org": "alice", "bob@example.org": "?", "eve@example.org": "?"} {
		req := httptest.NewRequest("POST", "/login", strings.NewReader(url.Values{"username": {addr}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if got := loginAccount(wk.Store.Settings(), req); got != want {
			t.Errorf("%s is keyed %q, want %q", addr, got, want)
		}
	}
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	h := web(wk).NewHandler()
	for range 5 {
		if w := gatesLogin(t, h, "alice@example.org", "guess"); w.Code != http.StatusOK {
			t.Fatalf("a wrong password: %d", w.Code)
		}
	}
	if w := gatesLogin(t, h, "alice", "alice-pw-1"); w.Code != http.StatusTooManyRequests || w.Header().Get("Set-Cookie") != "" {
		t.Errorf("alice after five wrong by her address: %d, cookie %q", w.Code, w.Header().Get("Set-Cookie"))
	}
}

// Each thing wrong with the setup form's name and password is said.
func TestSetupFormErrorSaysWhatIsWrong(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, password, again, want string }{
		{"Alice", "alice-pw-1", "alice-pw-1", "A user name has lowercase letters, digits and hyphens"},
		{"me", "alice-pw-1", "alice-pw-1", people.ReservedNameMsg("me").String()},
		{"alice", "short", "short", "Choose a password of at least 8 characters."},
		{"alice", "alice-pw-1", "alice-pw-2", "The passwords differ."},
		{"alice", "alice-pw-1", "alice-pw-1", ""},
	} {
		req := httptest.NewRequest("POST", "/setup", strings.NewReader(url.Values{"again": {c.again}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		got := setupFormError(req, c.name, c.password)
		if c.want == "" && got != "" || !strings.HasPrefix(got, c.want) {
			t.Errorf("%v: %q", c, got)
		}
	}
}
