package web

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// gatesDo sends one request through the whole handler, as a browser on
// host would, and returns the answer.
func gatesDo(t *testing.T, h http.Handler, method, host, target string, header http.Header, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	var body *strings.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	} else {
		body = strings.NewReader("")
	}
	req := httptest.NewRequest(method, target, body)
	req.Host = host
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for k, vs := range header {
		req.Header[k] = vs
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

// gatesFrom is h asked from the address peer; httptest's own is another
// machine's.
func gatesFrom(h http.Handler, peer string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = peer
		h.ServeHTTP(w, r)
	})
}

// The Host check (DNS rebinding): which names get in, at any port and in
// any case, and the near misses that only start or end like one of them.
// Refused is 400, a page asked from this machine too, as a rebound name's
// request is; let in, /api/health answers 200.
func TestHostAllowedDecides(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, config string
		remote       bool
		in, out      []string
	}{
		{name: "localhost only",
			in: []string{"localhost", "localhost:5080", "LOCALHOST:5080", "127.0.0.1:1", "[::1]:5080", "[::1]"},
			out: []string{"evil.example", "localhost.evil.example", "evil.example:5080", "127.0.0.1.nip.io",
				"10.0.0.1", "10.0.0.1:5080", "127.0.0.2:5080", "[fe80::1]", "host.containers.internal", "wiki.example.org", ""}},
		{name: "hosts", config: "hosts = wiki.example.org, [::1]\n",
			in: []string{"wiki.example.org", "WIKI.Example.org:443", "localhost:5080", "[::1]:5080"},
			out: []string{"wiki.example.org.evil.example", "evil.wiki.example.org", "example.org", "xwiki.example.org",
				"10.0.0.1", "192.168.1.5:5080"}},
		{name: "allow remote", remote: true,
			in: []string{"10.0.0.1", "10.0.0.1:5080", "[fe80::1]:5080", "[2001:db8::1]", "host.containers.internal",
				"HOST.CONTAINERS.INTERNAL:5080", "localhost"},
			out: []string{"evil.example", "10.0.0.1.nip.io", "internal", "x.internal.evil.example", "x.internalx",
				"10.0.0.256", "1.2.3"}},
		// With hosts, ZONE_ALLOW_REMOTE lets in no address or .internal
		// name beyond them.
		{name: "allow remote with hosts", config: "hosts = wiki.example.org, [::1]\n", remote: true,
			in: []string{"wiki.example.org:443", "WIKI.Example.org", "localhost", "[::1]:5080"},
			out: []string{"10.0.0.1", "192.168.1.5:5080", "[fe80::1]", "host.containers.internal", "evil.example",
				"wiki.example.org.evil.example"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			wk, _ := wikitest.ConfigWiki(t, c.config)
			wikitest.Set(t, &wk.Store.Cfg.AllowRemote, c.remote)
			h := web(wk).NewHandler()
			local := gatesFrom(h, "127.0.0.1:50000")
			for _, host := range c.in {
				if w := gatesDo(t, h, "GET", host, "/api/health", nil, nil); w.Code != http.StatusOK {
					t.Errorf("host %q refused: %d %s", host, w.Code, w.Body)
				}
				// No users yet: a page let in is sent to /setup.
				if w := gatesDo(t, local, "GET", host, "/page/main/index", nil, nil); !gateHeld(w) {
					t.Errorf("host %q refused a page: %d %s", host, w.Code, w.Body)
				}
			}
			for _, host := range c.out {
				for path, asked := range map[string]http.Handler{"/api/health": h, "/page/main/index": local} {
					w := gatesDo(t, asked, "GET", host, path, nil, nil)
					if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "isn't reached by the name") {
						t.Errorf("host %q let in to %s: %d %s", host, path, w.Code, w.Body)
					}
				}
			}
		})
	}
}

// Over https (Zonewiki's own TLS, or a proxy's X-Forwarded-Proto: https) a
// write's Origin must be https too: a page on http:// of the same host,
// which a network attacker may serve, can't write.
func TestCrossSiteHTTPSOrigin(t *testing.T) {
	t.Parallel()
	const host = "wiki.example.org"
	for _, c := range []struct {
		proto, origin string
		cross         bool
	}{
		{"https", "http://wiki.example.org", true},
		{"https", "//wiki.example.org", true},
		{"https", "https://wiki.example.org", false},
		{"https", "HTTPS://wiki.example.org", false},
		{"https", "", false}, // no Origin header at all
		{"http", "http://wiki.example.org", false},
	} {
		req := httptest.NewRequest("POST", "/x", nil)
		req.Host = host
		req.Header.Set("X-Forwarded-Proto", c.proto)
		if c.origin != "" {
			req.Header.Set("Origin", c.origin)
		}
		if got := crossSite(req); got != c.cross {
			t.Errorf("X-Forwarded-Proto %s, Origin %q: cross-site %v, want %v", c.proto, c.origin, got, c.cross)
		}
	}
	req := httptest.NewRequest("POST", "/x", nil)
	req.Host = host
	req.TLS = &tls.ConnectionState{}
	req.Header.Set("Origin", "http://wiki.example.org")
	if !crossSite(req) {
		t.Error("an http Origin on a TLS request isn't cross-site")
	}
}

// Cross-site writes: an Origin of another host, port or none parsable, or
// "null", is refused (403) on every writing method; no Origin (curl), a
// read, or Zonewiki's own origin passes.
func TestCrossSiteDecides(t *testing.T) {
	t.Parallel()
	const host = "localhost:5080"
	for _, c := range []struct {
		method, origin string
		cross          bool
	}{
		{"POST", "http://localhost:5080", false},
		// Behind a proxy that ends TLS without saying so (no
		// X-Forwarded-Proto), the request reads as http, and over http
		// only the host and port are compared.
		{"POST", "https://localhost:5080", false},
		{"GET", "http://evil.example", false},
		{"HEAD", "null", false},
		{"OPTIONS", "http://evil.example", false},
		{"POST", "null", true},
		{"POST", "http://evil.example", true},
		{"PUT", "http://evil.example", true},
		{"PATCH", "http://evil.example", true},
		{"DELETE", "http://evil.example", true},
		{"POST", "http://localhost:5081", true},
		{"POST", "http://localhost:50801", true},
		{"POST", "http://localhost", true},
		{"POST", "http://localhost:5080.evil.example", true},
		{"POST", "http://localhost:5080@evil.example", true},
		{"POST", "http://evil.example/localhost:5080", true},
		{"POST", "localhost:5080", true},
		{"POST", "", true},
		{"POST", "http://[::1", true},
		{"POST", "http://local host:5080", true},
	} {
		req := httptest.NewRequest(c.method, "/x", nil)
		req.Host = host
		req.Header.Set("Origin", c.origin)
		if got := crossSite(req); got != c.cross {
			t.Errorf("%s Origin %q: cross-site %v, want %v", c.method, c.origin, got, c.cross)
		}
	}
	req := httptest.NewRequest("POST", "/x", nil)
	req.Host = host
	if crossSite(req) {
		t.Error("a POST without Origin is cross-site")
	}

	wk, _ := wikitest.ConfigWiki(t, "")
	h := web(wk).NewHandler()
	form := url.Values{"text": {"x"}}
	w := gatesDo(t, h, "POST", host, "/edit/gates", http.Header{"Origin": {"http://evil.example"}}, form)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "Cross-site request refused") {
		t.Errorf("a cross-site write: %d %s", w.Code, w.Body)
	}
	w = gatesDo(t, h, "POST", host, "/edit/gates", http.Header{"Origin": {"null"}}, form)
	if w.Code != http.StatusForbidden {
		t.Errorf("a write from Origin null: %d %s", w.Code, w.Body)
	}
	w = gatesDo(t, h, "POST", host, "/edit/gates", http.Header{"Origin": {"http://" + host}}, form)
	if strings.Contains(w.Body.String(), "Cross-site") {
		t.Errorf("a same-origin write refused: %d %s", w.Code, w.Body)
	}
}

// A link's ping (hyperlink auditing) is known by its headers or its type,
// in any case and with parameters; a type that only starts like it isn't one.
func TestIsPingDecides(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		header http.Header
		ping   bool
	}{
		{http.Header{"Ping-To": {"http://localhost:5080/x"}}, true},
		{http.Header{"Ping-From": {"http://localhost:5080/y"}}, true},
		{http.Header{"Content-Type": {"text/ping"}}, true},
		{http.Header{"Content-Type": {"TEXT/Ping; charset=utf-8"}}, true},
		{http.Header{"Content-Type": {" text/ping "}}, true},
		{http.Header{"Content-Type": {"text/pinger"}}, false},
		{http.Header{"Content-Type": {"text/plain"}}, false},
		{http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}, false},
		{http.Header{"Ping-To": {""}}, false},
		{http.Header{}, false},
	} {
		req := httptest.NewRequest("POST", "/x", nil)
		for k, vs := range c.header {
			req.Header[k] = vs
		}
		if got := isPing(req); got != c.ping {
			t.Errorf("%v: ping %v, want %v", c.header, got, c.ping)
		}
	}

	wk, _ := wikitest.ConfigWiki(t, "")
	h := web(wk).NewHandler()
	for _, hd := range []http.Header{
		{"Ping-To": {"http://localhost:5080/page/x"}, "Origin": {"http://localhost:5080"}},
		{"Ping-From": {"http://localhost:5080/page/x"}},
		{"Content-Type": {"text/ping"}, "Origin": {"http://localhost:5080"}},
		{"Content-Type": {"Text/Ping; charset=x"}, "Origin": {"http://localhost:5080"}},
	} {
		for _, path := range []string{"/edit/gates", "/delete/gates"} {
			w := gatesDo(t, gatesFrom(h, "127.0.0.1:50000"), "POST", "localhost:5080", path, hd, url.Values{"text": {"x"}})
			if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "ping changes nothing") {
				t.Errorf("a ping %v to %s: %d %s", hd, path, w.Code, w.Body)
			}
		}
	}
}

// While the wiki has no users, on localhost too, only the setup page, the
// healthcheck, sign-out and reading the browser code answer; /login only
// with the wiki's own password. A path that only looks like one of them,
// and /mcp, OAuth, sign-up and the welcome page, is sent to /setup (a
// page) or refused (anything else).
func TestSetupExemptDecides(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWiki(t, "")
	sv := web(wk)
	if !needsSetup(wk.Store.Settings()) {
		t.Fatal("the wiki doesn't wait for its first login")
	}
	h := sv.NewHandler()
	const host = "localhost:5080"
	for _, c := range []struct{ method, path string }{
		{"GET", "/setup"}, {"GET", "/api/health"}, {"POST", "/logout"},
		{"GET", "/public/app.js"}, {"HEAD", "/public/app.js"}, {"GET", "/public/nothing-here"},
	} {
		w := gatesDo(t, h, c.method, host, c.path, nil, nil)
		if (w.Code == http.StatusFound && w.Header().Get("Location") == "/setup") ||
			strings.Contains(w.Body.String(), setupFirstMsg) {
			t.Errorf("%s %s held for setup: %d %s", c.method, c.path, w.Code, w.Body)
		}
	}
	for _, c := range []struct {
		method, path string
		code         int
	}{
		{"GET", "/", http.StatusFound},
		{"GET", "/page/index", http.StatusFound},
		{"GET", "/mcp", http.StatusFound},
		{"POST", "/mcp", http.StatusForbidden},
		{"GET", "/login", http.StatusFound},
		{"POST", "/login", http.StatusForbidden},
		{"GET", "/signup", http.StatusFound},
		{"GET", "/welcome/x", http.StatusFound},
		{"GET", "/oauth/authorize", http.StatusFound},
		{"POST", "/oauth/token", http.StatusForbidden},
		{"POST", "/oauth/register", http.StatusForbidden},
		{"GET", "/.well-known/oauth-authorization-server", http.StatusFound},
		{"POST", "/api/save/hole", http.StatusForbidden},
		{"GET", "/setupx", http.StatusFound},
		{"GET", "/setup/", http.StatusFound},
		{"GET", "/Setup", http.StatusFound},
		{"GET", "/public", http.StatusFound},
		{"GET", "/mcp/x", http.StatusFound},
		{"GET", "/x/public/app.js", http.StatusFound},
		{"GET", "/api/healthz", http.StatusForbidden},
		{"GET", "/api/health/x", http.StatusForbidden},
		{"POST", "/setupx", http.StatusForbidden},
		{"POST", "/public/app.js", http.StatusForbidden},
		{"PUT", "/public/app.js", http.StatusForbidden},
		{"DELETE", "/public/x", http.StatusForbidden},
	} {
		w := gatesDo(t, h, c.method, host, c.path, nil, nil)
		switch c.code {
		case http.StatusFound:
			if w.Code != http.StatusFound || w.Header().Get("Location") != "/setup" {
				t.Errorf("%s %s: %d to %q, want sent to /setup", c.method, c.path, w.Code, w.Header().Get("Location"))
			}
		case http.StatusForbidden:
			if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), setupFirstMsg) {
				t.Errorf("%s %s: %d %s, want refused for setup", c.method, c.path, w.Code, w.Body)
			}
		}
	}
	// "/public/../setup" isn't resolved to an exempt path: refused whole.
	if w := gatesDo(t, h, "GET", host, "/public/../x", nil, nil); w.Code != http.StatusBadRequest {
		t.Errorf("a path with ..: %d", w.Code)
	}
}

// /setup once the wiki has users, an old no-login line beside them or
// not, sends the browser home: the form never answers there.
func TestSetupRouteClosedSendsHome(t *testing.T) {
	t.Parallel()
	for name, config := range map[string]string{
		"user":          "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\n",
		"user no-login": "no-login = yes\n[user alice]\npassword = " + people.HashPassword("alice-pw") + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			wk, _ := wikitest.ConfigWiki(t, config)
			sv := web(wk)
			before := wk.Store.Settings().PasswordHash
			for _, m := range []string{"GET", "POST"} {
				req := httptest.NewRequest(m, "/setup", strings.NewReader(url.Values{"password": {"taken-over-1"}}.Encode()))
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				w := httptest.NewRecorder()
				sv.setupRoute(w, req)
				if w.Code != http.StatusFound || w.Header().Get("Location") != "/" {
					t.Errorf("%s /setup: %d to %q", m, w.Code, w.Header().Get("Location"))
				}
			}
			if wk.Store.Settings().PasswordHash != before {
				t.Error("the form set the password")
			}
		})
	}
}

// gatesLogin posts the login form from one client and returns the answer.
func gatesLogin(t *testing.T, h http.Handler, user, password string) *httptest.ResponseRecorder {
	t.Helper()
	form := url.Values{"password": {password}}
	if user != "" {
		form.Set("username", user)
	}
	return gatesDo(t, h, "POST", "localhost:5080", "/login", nil, form)
}

// An old no-login = yes opens nothing: a wiki without users waits for its
// first one, the line or not. A page goes to /setup, /login too (no wiki
// password to sign in with), anything else is refused, and /setup shows
// its form.
func TestNoLoginLineOpensNothing(t *testing.T) {
	t.Parallel()
	for _, config := range []string{"no-login = yes\n", "no-login = no\n", ""} {
		wk, _ := wikitest.ConfigWiki(t, config)
		if !needsSetup(wk.Store.Settings()) {
			t.Errorf("%q: no gate", config)
		}
		h := web(wk).NewHandler()
		for _, req := range []struct{ method, path string }{{"GET", "/"}, {"GET", "/login"}, {"POST", "/login"}, {"POST", "/api/save/p"}} {
			w := gatesDo(t, h, req.method, "localhost:5080", req.path, nil, url.Values{"password": {""}})
			if !gateHeld(w) || w.Header().Get("Set-Cookie") != "" {
				t.Errorf("%q, %s %s: %d to %q", config, req.method, req.path, w.Code, w.Header().Get("Location"))
			}
		}
		if w := gatesDo(t, h, "GET", "localhost:5080", "/setup", nil, nil); w.Code != http.StatusOK ||
			!strings.Contains(w.Body.String(), `name="username"`) {
			t.Errorf("%q, GET /setup: %d", config, w.Code)
		}
	}
}

// The wiki's password (no users) is checked whatever name the form sends;
// a wrong one gets no session, and past five the right one waits (429).
func TestLoginWithTheWikisPassword(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWiki(t, "password = "+people.HashPassword("wiki-pw-1")+"\n")
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	h := web(wk).NewHandler()
	if w := gatesLogin(t, h, "anyone", "wiki-pw-1"); w.Code != http.StatusFound || w.Header().Get("Set-Cookie") == "" {
		t.Fatalf("the right password: %d, cookie %q", w.Code, w.Header().Get("Set-Cookie"))
	}
	for _, pw := range []string{"", "wiki-pw-2", "WIKI-PW-1", "wiki-pw-1 ", "wiki-pw-"} {
		w := gatesLogin(t, h, "", pw)
		if w.Code != http.StatusOK || w.Header().Get("Set-Cookie") != "" || !strings.Contains(w.Body.String(), "Incorrect password.") {
			t.Errorf("password %q: %d, cookie %q", pw, w.Code, w.Header().Get("Set-Cookie"))
		}
	}
	w := gatesLogin(t, h, "", "wiki-pw-1")
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Set-Cookie") != "" || !strings.Contains(w.Body.String(), "Try again in") {
		t.Errorf("the right password after five wrong: %d, cookie %q", w.Code, w.Header().Get("Set-Cookie"))
	}
}

// loginAccount: the throttle's key for a try. A name is compared as the
// user's (case and spaces dropped); whatever is no user name counts as
// one key, "?", so made-up names can't each get five tries of their own.
func TestLoginAccountKeys(t *testing.T) {
	t.Parallel()
	keyOf := func(s *wiki.Settings, name string) string {
		req := httptest.NewRequest("POST", "/login", strings.NewReader(url.Values{"username": {name}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return loginAccount(s, req)
	}
	noUsers, _ := wikitest.ConfigWiki(t, "password = "+people.HashPassword("wiki-pw-1")+"\n")
	for _, name := range []string{"", "alice", "?", "a b"} {
		if k := keyOf(noUsers.Store.Settings(), name); k != "" {
			t.Errorf("without users %q is keyed %q", name, k)
		}
	}
	users, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n")
	for name, want := range map[string]string{
		"alice": "alice", " Alice ": "alice", "ALICE": "alice", "bob": "bob", "a-b-1": "a-b-1",
		strings.Repeat("a", 64): strings.Repeat("a", 64), strings.Repeat("a", 65): "?",
		"": "?", "a b": "?", "../alice": "?", "alice/x": "?", "-alice": "?", "alice-": "?", "a--b": "?",
		"alice\x00": "?", "älice": "?", "alice@example.org": "?",
	} {
		if k := keyOf(users.Store.Settings(), name); k != want {
			t.Errorf("%q is keyed %q, want %q", name, k, want)
		}
	}

	users.SessionKey = []byte(strings.Repeat("k", 64))
	h := web(users).NewHandler()
	// Five made-up names, each wrong once: the sixth waits like a sixth
	// try of one name, though the client is far from its total.
	for _, name := range []string{"x y", "../x", strings.Repeat("z", 65), "a--b", "ÿ"} {
		if w := gatesLogin(t, h, name, "guess"); w.Code != http.StatusOK {
			t.Fatalf("%q: %d", name, w.Code)
		}
	}
	if w := gatesLogin(t, h, "made up", "guess"); w.Code != http.StatusTooManyRequests {
		t.Errorf("a sixth made-up name: %d, want 429", w.Code)
	}
	// A real name still has its own count, and one in other case or with
	// spaces is the same name.
	for _, name := range []string{"ALICE", " alice", "Alice ", "alice", "aLiCe"} {
		if w := gatesLogin(t, h, name, "guess"); w.Code != http.StatusOK {
			t.Fatalf("%q: %d", name, w.Code)
		}
	}
	if w := gatesLogin(t, h, "alice", "alice-pw"); w.Code != http.StatusTooManyRequests || w.Header().Get("Set-Cookie") != "" {
		t.Errorf("alice after five wrong in other spellings: %d, cookie %q", w.Code, w.Header().Get("Set-Cookie"))
	}
}

// gateSession: a session cookie of user, one of wk's users in effect
// (a session key set where wk has none).
func gateSession(t testing.TB, wk *wiki.Wiki, user string) *http.Cookie {
	t.Helper()
	if len(wk.SessionKey) == 0 {
		wk.SessionKey = []byte(strings.Repeat("k", 64))
	}
	w := httptest.NewRecorder()
	web(wk).setSession(w, httptest.NewRequest("GET", "/", nil), user)
	cookie := setupCookie(w)
	if cookie == nil {
		t.Fatal("no session cookie")
	}
	return cookie
}

// gateSignedIn: wk's handler past the first-run gate, every request
// signed in as alice, an admin, the wiki's one user: for a test of
// something else that ran on a wiki without users (no-login = yes) before
// no-login went.
func gateSignedIn(t testing.TB, wk *wiki.Wiki) http.Handler {
	t.Helper()
	wk.Store.Settings().Users = map[string]*wiki.User{"alice": {Name: "alice", Role: people.RoleAdmin}}
	cookie := gateSession(t, wk, "alice")
	h := web(wk).NewHandler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.AddCookie(cookie)
		h.ServeHTTP(w, r)
	})
}

// gateHeld: the answer is the first-run gate's: a page sent to /setup, or
// anything else refused with setupFirstMsg.
func gateHeld(w *httptest.ResponseRecorder) bool {
	return w.Code == http.StatusFound && w.Header().Get("Location") == "/setup" ||
		w.Code == http.StatusForbidden && strings.Contains(w.Body.String(), setupFirstMsg)
}

// gateWikiPassword: a wiki with its own password and no users, its
// handler, and a session of "" signed in with that password.
func gateWikiPassword(t *testing.T) (*wiki.Wiki, *Server, http.Handler, *http.Cookie) {
	t.Helper()
	wk, _ := wikitest.ConfigWiki(t, "password = "+people.HashPassword("wiki-pw-1")+"\n")
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	sv := web(wk)
	h := sv.NewHandler()
	w := gatesLogin(t, h, "", "wiki-pw-1")
	cookie := setupCookie(w)
	if w.Code != http.StatusFound || cookie == nil {
		t.Fatalf("/login with the wiki's password before the naming: %d to %q", w.Code, w.Header().Get("Location"))
	}
	return wk, sv, h, cookie
}

// Before the naming the wiki's own MCP token works nowhere, on localhost
// too: not for an assistant's upload or download, nor at /mcp
// (TestALeftoverWikiTokenLoadsAndOpensNothing).
func TestGateRefusesTheWikisTokenBeforeNaming(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWiki(t, "mcp-token = "+people.HashToken("wiki-token-1")+"\n")
	if err := os.MkdirAll(filepath.Join(wk.Store.Cfg.Data, layouttest.Uploads(layouttest.Main)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, layouttest.Uploads(layouttest.Main), "x.png"), []byte("\x89PNG"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := web(wk).NewHandler()
	for _, c := range []struct{ method, path string }{{"POST", "/api/upload"}, {"GET", "/uploads/main/x.png"}, {"HEAD", "/uploads/main/x.png"}} {
		if w := gatesDo(t, h, c.method, "localhost:5080", c.path, http.Header{"Authorization": {"Bearer wiki-token-1"}}, nil); !gateHeld(w) {
			t.Errorf("%s %s with the wiki's token: %d %.200s", c.method, c.path, w.Code, w.Body)
		}
	}
}

// A leftover mcp-token or mcp-read-token line of a wiki not yet named is
// a known setting nothing reads, whatever its value (even not a hash, or
// both the same): the wiki loads its settings and starts, and the token
// opens nothing, neither at /mcp nor as an asker.
func TestALeftoverWikiTokenLoadsAndOpensNothing(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"mcp-token = wiki-token-1\n", "mcp-token = " + people.HashToken("wiki-token-1") + "\n",
		"mcp-token = " + people.HashToken("wiki-token-1") + "\nmcp-read-token = " + people.HashToken("wiki-token-1") + "\n"} {
		wk, _ := wikitest.ConfigWiki(t, text)
		sv := web(wk)
		req := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Host = "localhost:5080"
		req.Header = http.Header{"Authorization": {"Bearer wiki-token-1"}, "Content-Type": {"application/json"},
			"Accept": {"application/json, text/event-stream"}}
		if user, _, _, ok := sv.mcpAuthorized(req); ok {
			t.Errorf("%q: mcpAuthorized: %+v", text, user)
		}
		w := httptest.NewRecorder()
		sv.NewHandler().ServeHTTP(w, req)
		if !gateHeld(w) {
			t.Errorf("%q: /mcp: %d %.200s", text, w.Code, w.Body)
		}
	}
}

// Behind the gate too, a token never becomes an asker of no user: the
// wiki's old token (a wiki not yet named) is no way in, neither at /mcp
// nor for an upload or download (tokenRequest), which commits.
func TestATokenNeverActsAsNoUser(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWiki(t, "mcp-token = "+people.HashToken("wiki-token-1")+"\n")
	sv := web(wk)
	req := httptest.NewRequest("POST", "/api/upload", nil)
	req.Header.Set("Authorization", "Bearer wiki-token-1")
	if user, _, _, ok := sv.mcpAuthorized(req); ok {
		t.Errorf("mcpAuthorized with the wiki's token: %+v", user)
	}
	w := httptest.NewRecorder()
	if _, ok := sv.tokenRequest(w, req); ok || w.Code != http.StatusUnauthorized {
		t.Errorf("tokenRequest with the wiki's token: %v %d", ok, w.Code)
	}
	// Whatever a token resolves to, an asker of no name is refused at the
	// end of mcpAuthorized: here a user entry without a name (none that a
	// settings file gives, set by hand).
	wk.Store.Settings().Users = map[string]*wiki.User{"x": {MCPToken: people.HashToken("nameless-1")}}
	req.Header.Set("Authorization", "Bearer nameless-1")
	if user, _, _, ok := sv.mcpAuthorized(req); ok {
		t.Errorf("mcpAuthorized with a nameless user's token: %+v", user)
	}
}

// A wiki with only its own password has no OAuth, and no connection of
// "" counts as one that may be, behind the gate too.
func TestNoConnectionWithoutAUser(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWiki(t, "password = "+people.HashPassword("wiki-pw-1")+"\n")
	if s := wk.Store.Settings(); oauthOn(s) || validGrantUser(s, "") {
		t.Errorf("without users: OAuth on %v, a connection of \"\" valid %v", oauthOn(s), validGrantUser(s, ""))
	}
}

// A wiki with only its own password: a connection of "" gets no new
// tokens, and the one signed in with the password reaches no OAuth
// screen, before the naming.
func TestGateRefusesOAuthBeforeNaming(t *testing.T) {
	t.Parallel()
	wk, sv, h, cookie := gateWikiPassword(t)
	clientID := oauthClient{Name: "C", Redirects: []string{"https://client.example/cb"}}.id(sv)
	// On disk from before (NewGrant makes none of "").
	later := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	grant := fmt.Sprintf(`[{"id": "g", "user": "", "client": "C", "client_hash": %q, "redirect": "client.example",
  "access": %q, "access_expires": %q, "refresh": %q, "refresh_expires": %q}]`+"\n",
		people.HashToken(clientID), people.HashToken("access-1"), later, people.HashToken("refresh-1"), later)
	if err := os.MkdirAll(wk.Store.StatePath(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wk.Store.StatePath("grants"), []byte(grant), 0o600); err != nil {
		t.Fatal(err)
	}
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {"refresh-1"}, "client_id": {clientID}}
	if w := gatesDo(t, h, "POST", "localhost:5080", "/oauth/token", nil, form); !gateHeld(w) {
		t.Errorf("/oauth/token with a grant of \"\": %d %.200s", w.Code, w.Body)
	}
	q := url.Values{"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {"https://client.example/cb"},
		"code_challenge": {strings.Repeat("a", 43)}, "code_challenge_method": {"S256"}, "state": {"s"}}
	req := httptest.NewRequest("GET", "/oauth/authorize?"+q.Encode(), nil)
	req.Host = "localhost:5080"
	req.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if !gateHeld(w) {
		t.Errorf("/oauth/authorize as \"\": %d %.200s", w.Code, w.Body)
	}
	for _, p := range []string{"/oauth/register", "/mcp"} {
		if w := gatesDo(t, h, "POST", "localhost:5080", p, http.Header{"Cookie": {cookie.String()}}, nil); !gateHeld(w) {
			t.Errorf("POST %s as \"\": %d %.200s", p, w.Code, w.Body)
		}
	}
	for _, p := range []string{"/.well-known/oauth-authorization-server", "/.well-known/oauth-protected-resource"} {
		if w := gatesDo(t, h, "GET", "localhost:5080", p, nil, nil); !gateHeld(w) {
			t.Errorf("GET %s: %d", p, w.Code)
		}
	}
}

// Before the naming, /login answers where the wiki has its own password
// (whoever names it signs in with it first), and /logout answers always:
// a session of "" on a shared machine can end.
func TestGateLetsLoginAndLogoutThrough(t *testing.T) {
	t.Parallel()
	_, sv, h, cookie := gateWikiPassword(t)
	if w := gatesDo(t, h, "GET", "localhost:5080", "/login?next=/setup", nil, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `name="password"`) {
		t.Errorf("GET /login: %d", w.Code)
	}
	req := httptest.NewRequest("POST", "/logout", nil)
	req.Host = "localhost:5080"
	req.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if gateHeld(w) || w.Code != http.StatusFound {
		t.Fatalf("/logout: %d to %q", w.Code, w.Header().Get("Location"))
	}
	req = httptest.NewRequest("GET", "/setup", nil)
	req.AddCookie(cookie)
	if _, ok, _, _ := sv.signedIn(sv.wk.Store.Settings(), req); ok {
		t.Error("the session of \"\" lives on after /logout")
	}
}

// Before the naming, /api/health says a settings error to no one, not to
// the one signed in with the wiki's password either: the error may name
// users.
func TestGateHealthSaysNoSettingsErrorBeforeNaming(t *testing.T) {
	t.Parallel()
	wk, path := wikitest.ConfigWiki(t, "password = "+people.HashPassword("wiki-pw-1")+"\n")
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	h := web(wk).NewHandler()
	cookie := setupCookie(gatesLogin(t, h, "", "wiki-pw-1"))
	setupAppend(t, path, "[user secret-name]\nrole = nonsense\n")
	for _, c := range []*http.Cookie{nil, cookie} {
		req := httptest.NewRequest("GET", "/api/health", nil)
		req.Host = "localhost:5080"
		if c != nil {
			req.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "secret-name") || strings.Contains(w.Body.String(), "nonsense") {
			t.Errorf("/api/health, cookie %v: %d %s", c != nil, w.Code, w.Body)
		}
	}
}

// setupSend sends /setup straight to its route (no checks, so no reload
// before it) with the form, if any, and the cookie, if any.
func setupSend(t *testing.T, sv *Server, form url.Values, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("GET", "/setup", nil)
	if form != nil {
		req = httptest.NewRequest("POST", "/setup", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Host = "localhost:5080"
	if cookie != nil {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	sv.setupRoute(w, req)
	return w
}

// setupCookie: the session cookie an answer set, nil for none.
func setupCookie(w *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Value != "" {
			return c
		}
	}
	return nil
}

// setupAlice: the setup form for alice.
var setupAlice = url.Values{"username": {"alice"}, "password": {"alice-pw-1"}, "again": {"alice-pw-1"}}

// The form names the wiki: its first user, an admin, signed in, and the
// wiki's own tokens gone; a name is needed.
func TestSetupNamesTheFirstUser(t *testing.T) {
	t.Parallel()
	wk, path := wikitest.ConfigWiki(t, "mcp-token = sha256:"+strings.Repeat("a", 64)+"\nmcp-read-token = sha256:"+strings.Repeat("b", 64)+"\n")
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	sv := web(wk)
	w := setupSend(t, sv, nil, nil)
	_, form, _ := strings.Cut(w.Body.String(), `<form class="login-form"`)
	form, _, _ = strings.Cut(form, "</form>")
	if w.Code != http.StatusOK || !strings.Contains(form, `name="username"`) || !strings.Contains(form, "required>") ||
		strings.Contains(form, "optional") || strings.Contains(form, "no-login") {
		t.Fatalf("GET /setup: %d %s", w.Code, form)
	}
	w = setupSend(t, sv, url.Values{"username": {""}, "password": {"wiki-pw-1"}, "again": {"wiki-pw-1"}}, nil)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "Choose a user name") || wikitest.FileText(t, path) == "" ||
		strings.Contains(wikitest.FileText(t, path), "password") {
		t.Errorf("a form without a name: %d, file %q", w.Code, wikitest.FileText(t, path))
	}
	w = setupSend(t, sv, setupAlice, nil)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" || setupCookie(w) == nil {
		t.Fatalf("POST /setup: %d to %q %s", w.Code, w.Header().Get("Location"), w.Body)
	}
	if u := wk.Store.Settings().Users["alice"]; u == nil || !wk.Store.Settings().IsAdmin("alice") {
		t.Errorf("alice isn't an admin in effect: %+v", u)
	}
	if text := wikitest.FileText(t, path); strings.Contains(text, "mcp-token") || strings.Contains(text, "mcp-read-token") {
		t.Errorf("the wiki's tokens are left: %q", text)
	}
}

// A wiki with its own password is named only by whoever signed in with
// it: the form sends others to the login, which comes back to /setup
// (a next elsewhere goes home); signed in, the form names the first user
// and the password goes.
func TestSetupWithTheWikisPasswordSignsInFirst(t *testing.T) {
	t.Parallel()
	wk, path := wikitest.ConfigWiki(t, "password = "+people.HashPassword("wiki-pw-1")+"\n")
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	sv := web(wk)
	h := sv.NewHandler()
	before := wikitest.FileText(t, path)
	for _, form := range []url.Values{nil, setupAlice} {
		w := setupSend(t, sv, form, nil)
		if w.Code/100 != 3 || w.Header().Get("Location") != "/login?next=/setup" || wikitest.FileText(t, path) != before {
			t.Errorf("anonymous %v: %d to %q", form != nil, w.Code, w.Header().Get("Location"))
		}
	}
	for next, want := range map[string]string{"/setup": "/setup", "//evil.example/setup": "/", "https://evil.example": "/"} {
		w := gatesDo(t, h, "POST", "localhost:5080", "/login?next="+url.QueryEscape(next), nil, url.Values{"password": {"wiki-pw-1"}})
		if w.Code != http.StatusFound || w.Header().Get("Location") != want {
			t.Errorf("login with next %q: %d to %q, want %q", next, w.Code, w.Header().Get("Location"), want)
		}
	}
	w := gatesDo(t, h, "POST", "localhost:5080", "/login?next=/setup", nil, url.Values{"password": {"wiki-pw-1"}})
	cookie := setupCookie(w)
	if w := setupSend(t, sv, nil, cookie); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `name="username"`) {
		t.Fatalf("GET /setup signed in: %d", w.Code)
	}
	if w := setupSend(t, sv, setupAlice, cookie); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" {
		t.Fatalf("POST /setup signed in: %d to %q %s", w.Code, w.Header().Get("Location"), w.Body)
	}
	f, err := people.ReadConfigFile(path)
	if err != nil || f.User("alice") == nil || f.Top["password"] != (settingsfile.Value{}) || wk.Store.Settings().Users["alice"] == nil {
		t.Errorf("signed in, the form didn't name alice or left the wiki's password: %v %q", err, wikitest.FileText(t, path))
	}
}

// The wiki's password in effect, its line taken out of the file by hand
// (a reload refuses that, so it stays in effect): an anonymous form is
// refused, nothing written.
func TestSetupWithThePasswordInEffectOnlyIsRefused(t *testing.T) {
	t.Parallel()
	wk, path := wikitest.ConfigWiki(t, "password = "+people.HashPassword("wiki-pw-1")+"\n")
	sv := web(wk)
	if err := settingsfile.Write(path, "# by hand\n"); err != nil {
		t.Fatal(err)
	}
	wk.Spaces.ReloadSettings()
	if wk.Store.Settings().PasswordHash == "" {
		t.Fatal("the reload took the password away")
	}
	w := setupSend(t, sv, setupAlice, nil)
	if w.Code/100 != 3 || w.Header().Get("Location") != "/login?next=/setup" || setupCookie(w) != nil {
		t.Errorf("anonymous POST: %d to %q", w.Code, w.Header().Get("Location"))
	}
	if text := wikitest.FileText(t, path); text != "# by hand\n" {
		t.Errorf("the form wrote %q", text)
	}
}

// The wiki's password in the file, written by hand and not yet in effect:
// an anonymous form is refused, nothing written; one signed in with that
// password names the wiki.
func TestSetupWithThePasswordInTheFileOnlyIsRefused(t *testing.T) {
	t.Parallel()
	wk, path := wikitest.ConfigWiki(t, "")
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	sv := web(wk)
	hash := people.HashPassword("wiki-pw-1")
	text := "password = " + hash + "\n"
	if err := settingsfile.Write(path, text); err != nil {
		t.Fatal(err)
	}
	w := setupSend(t, sv, setupAlice, nil)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "sign in with it first") || wikitest.FileText(t, path) != text {
		t.Errorf("anonymous POST: %d %s, file %q", w.Code, w.Body, wikitest.FileText(t, path))
	}
	clock := wikitest.Clock(t, wk, time.Now().Add(-sessionLifetime-time.Hour))
	expired := httptest.NewRecorder()
	sv.setSessionHash(expired, httptest.NewRequest("POST", "/login", nil), "", hash)
	*clock = time.Now()
	if w := setupSend(t, sv, setupAlice, setupCookie(expired)); w.Code != http.StatusBadRequest || wikitest.FileText(t, path) != text {
		t.Errorf("a session of the file's password past its lifetime: %d %s", w.Code, w.Body)
	}
	signed := httptest.NewRecorder()
	sv.setSessionHash(signed, httptest.NewRequest("POST", "/login", nil), "", hash)
	if w := setupSend(t, sv, setupAlice, setupCookie(signed)); w.Code != http.StatusSeeOther || !strings.Contains(wikitest.FileText(t, path), "[user alice]") {
		t.Errorf("signed in with the file's password: %d %s", w.Code, w.Body)
	}
}

// A settings error from before the form (a naming refused, a user's
// commit in the wiki's history): GET /setup shows no form and says no
// detail of it, POST gives no session and leaves the user out of effect.
// Where the form's own reload ends with the user not in effect, it says
// so, and not with that error.
func TestSetupWhenTheUserIsntInEffect(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "")
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	sv := web(wk)
	storetest.GitOn(t, wk.Store)
	page := "# P\n"
	wikitest.LandTexts(t, wk, "maria", "By maria", map[string]*string{"main/p.md": &page})
	if err := wk.Spaces.ChangeSettings("", func(f *settingsfile.File) error {
		f.Set("carol", "password", people.HashPassword("carol-pw-1"))
		return nil
	}); err == nil || wk.Store.SettingsError() == "" {
		t.Fatalf("carol's naming wasn't refused: %v", err)
	}
	stale := wk.Store.SettingsError()
	var got *httptest.ResponseRecorder
	logged := serverStateStderr(t, func() { got = setupSend(t, sv, nil, nil) })
	if body := got.Body.String(); strings.Contains(body, "maria") || !strings.Contains(body, "log") ||
		strings.Contains(body, `name="password"`) || !strings.Contains(logged, "maria") {
		t.Errorf("GET /setup with a settings error: %d %s, the log: %s", got.Code, body, logged)
	}
	w := setupSend(t, sv, setupAlice, nil)
	if w.Code != http.StatusBadRequest || setupCookie(w) != nil || strings.Contains(w.Body.String(), "maria") {
		t.Errorf("POST /setup: %d, cookie %v, %s", w.Code, setupCookie(w), w.Body)
	}
	if wk.Store.Settings().Users != nil {
		t.Error("alice is in effect")
	}
	// The user not in effect after the form's own reload: said so, not
	// with a settings error from before (one not of this change).
	if said := setupNotInEffect(stale, stale); said == stale || !strings.Contains(said, "send the form again") {
		t.Errorf("a settings error from before the change is said: %q", said)
	}
	logged = serverStateStderr(t, func() {
		if said := setupNotInEffect(stale, "this change's error"); strings.Contains(said, "this change's error") ||
			strings.Contains(said, "send the form again") {
			t.Errorf("this change's settings error isn't pointed to, or is shown: %q", said)
		}
	})
	if !strings.Contains(logged, "this change's error") {
		t.Errorf("this change's settings error isn't logged: %q", logged)
	}
}

// Before the naming, /setup says no error's detail to whoever reaches it
// (a user's name in the settings, a server path in git's): a plain
// sentence, the detail in the log, as /api/health does.
func TestSetupSaysNoErrorsDetail(t *testing.T) {
	wk, path := wikitest.ConfigWiki(t, "")
	sv := web(wk)
	setupAppend(t, path, "[user secret-name]\nrole = nonsense\n")
	wk.Spaces.ReloadSettings()
	var w *httptest.ResponseRecorder
	logged := serverStateStderr(t, func() { w = setupSend(t, sv, nil, nil) })
	if strings.Contains(w.Body.String(), "secret-name") || w.Code != http.StatusBadRequest || !strings.Contains(logged, "secret-name") {
		t.Errorf("GET /setup with a settings error: %d %s, the log: %s", w.Code, w.Body, logged)
	}
	for _, text := range []string{"[group secret-team]\nowners = Secret_Owner!\n", "trusted-proxies = secret-host-10.1.2.3\n"} {
		wk, path := wikitest.ConfigWiki(t, "")
		sv := web(wk)
		setupAppend(t, path, text) // no user named: the form gets as far as the write
		wk.Spaces.ReloadSettings()
		for _, form := range []url.Values{nil, setupAlice} {
			logged := serverStateStderr(t, func() { w = setupSend(t, sv, form, nil) })
			if strings.Contains(strings.ToLower(w.Body.String()), "secret") || w.Code != http.StatusBadRequest || !strings.Contains(logged, "secret") {
				t.Errorf("/setup (form %v) with the settings error of %q: %d %s, the log: %s", form != nil, text, w.Code, w.Body, logged)
			}
		}
	}
}

// Before the naming, /setup says nothing of git's error (a server path)
// where the history can't be read, which the naming asks
// (HadUsersBefore), or is gone since the start: the detail is in the log,
// and the wiki isn't named.
func TestSetupSaysNoGitErrorsDetail(t *testing.T) {
	wikitest.OnDiskOnly(t, "a .git git can't read")
	for name, c := range map[string]struct {
		lost string // removed of the wiki's folder
		left bool   // an empty .git in its place: a history git can't read
	}{"unreadable": {"main/.git", true}, ".git gone": {"main/.git", false}, "main/ gone": {"main", false}} {
		t.Run(name, func(t *testing.T) {
			wk, _ := wikitest.ConfigWiki(t, "")
			storetest.GitOn(t, wk.Store)
			sv := web(wk)
			main := filepath.Join(wk.Store.Cfg.Data, "main")
			if err := os.RemoveAll(filepath.Join(wk.Store.Cfg.Data, c.lost)); err != nil {
				t.Fatal(err)
			}
			if c.left {
				if err := os.MkdirAll(filepath.Join(main, ".git"), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			for _, form := range []url.Values{nil, setupAlice} {
				var w *httptest.ResponseRecorder
				logged := serverStateStderr(t, func() { w = setupSend(t, sv, form, nil) })
				if strings.Contains(w.Body.String(), wk.Store.Cfg.Data) || w.Code != http.StatusBadRequest ||
					!strings.Contains(logged, "in the browser (/setup)") || !strings.Contains(logged, main) {
					t.Errorf("/setup (form %v): %d %s, the log: %s", form != nil, w.Code, w.Body, logged)
				}
			}
			if wk.Store.Settings().Users != nil {
				t.Error("the wiki was named")
			}
		})
	}
}

// setupAppend: text added to the end of the file at path.
func setupAppend(t *testing.T, path, text string) {
	t.Helper()
	if err := settingsfile.Write(path, wikitest.FileText(t, path)+text); err != nil {
		t.Error(err)
	}
}

// A host's edit between the form's read and its write: the form reads the
// file once more and names the wiki, the edit kept.
func TestSetupAfterAHostsEdit(t *testing.T) {
	wk, path := wikitest.ConfigWiki(t, "")
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	sv := web(wk)
	var w *httptest.ResponseRecorder
	wikitest.SetupFileRace(t, wk, func() { w = setupSend(t, sv, setupAlice, nil) },
		func() { setupAppend(t, path, "# a host's note\n") })
	if w.Code != http.StatusSeeOther || setupCookie(w) == nil || wk.Store.Settings().Users["alice"] == nil ||
		!strings.Contains(wikitest.FileText(t, path), "# a host's note") {
		t.Errorf("POST /setup: %d %s, file %q", w.Code, w.Body, wikitest.FileText(t, path))
	}
}

// The file changed again, its user gone, between the form's write and the
// reload that would put them in effect: the form is told to send it again,
// with no session for a user who isn't in effect.
func TestSetupWhoseUserIsGoneBeforeTheReload(t *testing.T) {
	wk, path := wikitest.ConfigWiki(t, "")
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	sv := web(wk)
	var w *httptest.ResponseRecorder
	wikitest.SetupReloadRace(t, wk, "[user alice]", func() { w = setupSend(t, sv, setupAlice, nil) },
		func() error { return settingsfile.Write(path, "# moved\n") })
	if w.Code != http.StatusBadRequest || setupCookie(w) != nil || !strings.Contains(w.Body.String(), "send the form again") {
		t.Errorf("POST /setup: %d, cookie %v, %s", w.Code, setupCookie(w), w.Body)
	}
	if wk.Store.Settings().Users != nil {
		t.Error("alice is in effect")
	}
}

// The second read finds this form's own change in the file (the first
// failed after its write): it isn't made again, the first error is said.
func TestSetupOwnChangeIsNotMadeTwice(t *testing.T) {
	t.Parallel()
	first := errors.New("the first try's error")
	hash := people.HashPassword("alice-pw-1")
	f := wikitest.MustParse(t, "[user alice]\npassword = "+hash+"\nrole = admin\n")
	edit := firstLogin("alice", hash, func(string) bool { return false })
	if err := firstLoginAgain(first, "alice", hash, edit)(f); err != first {
		t.Errorf("own change in the file: %v, want the first error", err)
	}
	other := wikitest.MustParse(t, "[user alice]\npassword = "+people.HashPassword("alice-pw-1")+"\n")
	if err := firstLoginAgain(first, "alice", hash, edit)(other); !errors.Is(err, errHasLogin) {
		t.Errorf("another's alice in the file: %v, want errHasLogin", err)
	}
}

// An error that holds at the second read too (a value the settings refuse)
// is said on the form as a pointer to the log, which has it, not a server
// error.
func TestSetupAnErrorTwiceIsSaid(t *testing.T) {
	wk, path := wikitest.ConfigWiki(t, "")
	sv := web(wk)
	if err := settingsfile.Write(path, "query-log = maybe\n"); err != nil {
		t.Fatal(err)
	}
	var w *httptest.ResponseRecorder
	logged := serverStateStderr(t, func() { w = setupSend(t, sv, setupAlice, nil) })
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "see Zonewiki&#39;s log") ||
		strings.Contains(w.Body.String(), "maybe") || !strings.Contains(logged, "maybe") || setupCookie(w) != nil {
		t.Errorf("POST /setup: %d %s, the log: %s", w.Code, w.Body, logged)
	}
}

// An error of the naming that isn't a settings refusal (a disk's, naming
// the server's paths) isn't shown to the visitor: a fixed sentence is.
func TestSetupADiskErrorIsntShown(t *testing.T) {
	t.Parallel()
	err := &fs.PathError{Op: "open", Path: "/srv/wiki/.zone/config", Err: fs.ErrPermission}
	for _, err := range []error{err, fmt.Errorf(".zone/config: %w", err), fmt.Errorf("not changed: %w", err)} {
		if said := setupErrorSaid(err); strings.Contains(said, "/srv/wiki") || said == "" {
			t.Errorf("%v: said %q", err, said)
		}
	}
	if said := setupErrorSaid(errors.New("not changed: query-log = maybe isn't yes or no.")); said != settingsErrorSaid() {
		t.Errorf("a settings refusal isn't said as a pointer to the log: %q", said)
	}
}

// Two forms at once: the second reads the file before the first's write
// and writes after it. It is told to sign in (the first named the wiki),
// not a server error, and names no one.
func TestSetupSecondFormAtOnce(t *testing.T) {
	wk, path := wikitest.ConfigWiki(t, "")
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	sv := web(wk)
	var w *httptest.ResponseRecorder
	wikitest.SetupFileRace(t, wk, func() {
		w = setupSend(t, sv, url.Values{"username": {"mallory"}, "password": {"mallory-pw"}, "again": {"mallory-pw"}}, nil)
	}, func() {
		if err := settingsfile.Write(path, "[user alice]\npassword = "+people.HashPassword("alice-pw-1")+"\nrole = admin\n"); err != nil {
			t.Error(err)
		}
	})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/login" || strings.Contains(wikitest.FileText(t, path), "mallory") {
		t.Errorf("the second form: %d to %q %s, file %q", w.Code, w.Header().Get("Location"), w.Body, wikitest.FileText(t, path))
	}
}

// A session of the wiki's password, made before the naming, is no one's
// after it.
func TestSetupEndsTheWikisPasswordSessions(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWiki(t, "password = "+people.HashPassword("wiki-pw-1")+"\n")
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	sv := web(wk)
	h := sv.NewHandler()
	old := setupCookie(gatesDo(t, h, "POST", "localhost:5080", "/login", nil, url.Values{"password": {"wiki-pw-1"}}))
	if w := setupSend(t, sv, setupAlice, old); w.Code != http.StatusSeeOther {
		t.Fatalf("POST /setup: %d %s", w.Code, w.Body)
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(old)
	if user, ok, _, _ := sv.signedIn(wk.Store.Settings(), req); ok {
		t.Errorf("the session from before the naming is %q's", user)
	}
}
