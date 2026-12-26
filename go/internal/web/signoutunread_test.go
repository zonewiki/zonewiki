// While .zone/signed-out can't be read (docs/spec/security.md, Signing
// out): no session is let in, and all that needs none goes on.

package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki/wikitest"
)

// unreadSignOuts: a wiki with a page, alice and bob, and two sessions of
// alice's, the first signed out.
type unreadSignOuts struct {
	t             *testing.T
	sv            *Server
	h             http.Handler
	path          string
	ended, active *http.Cookie
}

func newUnreadSignOuts(t *testing.T) *unreadSignOuts {
	t.Helper()
	wk := wikitest.New(t, map[string]string{"main/index": "# Start\n\nzebrafinch\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	sv := web(wk)
	d := &unreadSignOuts{t: t, sv: sv, h: sv.NewHandler(), path: wk.Store.StatePath("signed-out"),
		ended: gateSession(t, wk, "alice"), active: gateSession(t, wk, "alice")}
	if w := d.do("POST", "/logout", d.ended, nil); w.Code != http.StatusFound {
		t.Fatalf("signing out: %d", w.Code)
	}
	return d
}

// do: one request through the whole handler, with cookie (nil: none).
func (d *unreadSignOuts) do(method, target string, cookie *http.Cookie, form url.Values) *httptest.ResponseRecorder {
	d.t.Helper()
	header := http.Header{}
	if cookie != nil {
		header.Set("Cookie", cookie.Name+"="+cookie.Value)
	}
	return gatesDo(d.t, d.h, method, "localhost:5080", target, header, form)
}

// damage: the file says text, and the server has yet to read it, as after
// a restart; what it said before.
func (d *unreadSignOuts) damage(text string) (was []byte) {
	d.t.Helper()
	was, err := os.ReadFile(d.path)
	if err != nil {
		d.t.Fatal(err)
	}
	d.write([]byte(text))
	d.sv.signedOut.until = nil
	return was
}

func (d *unreadSignOuts) write(b []byte) {
	d.t.Helper()
	if err := os.WriteFile(d.path, b, 0o600); err != nil {
		d.t.Fatal(err)
	}
}

// refused: w is the 503, which says no more than where to look.
func (d *unreadSignOuts) refused(what string, w *httptest.ResponseRecorder) {
	d.t.Helper()
	body := w.Body.String()
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(body, "see Zonewiki's log") ||
		strings.Contains(body, "signed-out") || strings.Contains(body, "zebrafinch") || w.Header().Get("Set-Cookie") != "" {
		d.t.Errorf("%s: %d, cookie %q: %.300s", what, w.Code, w.Header().Get("Set-Cookie"), body)
	}
}

// toLogin: w sends a request without a session to sign in.
func (d *unreadSignOuts) toLogin(what string, w *httptest.ResponseRecorder) {
	d.t.Helper()
	if w.Code != http.StatusFound || !strings.HasPrefix(w.Header().Get("Location"), "/login") {
		d.t.Errorf("%s: %d to %q", what, w.Code, w.Header().Get("Location"))
	}
}

// No session is let in while the file can't be read, a signed-out one's
// cookie above all, and once it can be, each is judged by it, with no
// restart. The log says why once, and again when the reason is another.
func TestNoSessionIsLetInWhileTheSignOutsCantBeRead(t *testing.T) {
	d := newUnreadSignOuts(t)
	logged := serverStateStderr(t, func() {
		was := d.damage("not json")
		d.refused("the signed-out session", d.do("GET", "/page/main/index", d.ended, nil))
		d.refused("another session", d.do("GET", "/page/main/index", d.active, nil))
		d.refused("a write", d.do("POST", "/api/preview", d.active, url.Values{"content": {"x"}}))
		d.write([]byte("null"))
		d.refused("a file that says null", d.do("GET", "/", d.active, nil))

		d.write(was)
		d.toLogin("the signed-out session, the file mended", d.do("GET", "/page/main/index", d.ended, nil))
		if w := d.do("GET", "/page/main/index", d.active, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "zebrafinch") {
			t.Errorf("another session, the file mended: %d", w.Code)
		}
	})
	if n := strings.Count(logged, "signed-out"); n != 2 {
		t.Errorf("logged %d times, want once for each reason: %s", n, logged)
	}
}

// A link that leads nowhere (a disk not mounted) is a list that can't be
// read, not a wiki where no one signed out.
func TestASignOutsLinkThatLeadsNowhereIsUnread(t *testing.T) {
	d := newUnreadSignOuts(t)
	d.damage("")
	if err := os.Remove(d.path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(d.path+"-away", d.path); err != nil {
		t.Fatal(err)
	}
	serverStateStderr(t, func() {
		d.refused("the signed-out session", d.do("GET", "/page/main/index", d.ended, nil))
		if err := d.sv.signOut("another"); err == nil {
			t.Error("a sign-out over the link says nothing")
		}
	})
	if err := os.Remove(d.path); err != nil {
		t.Fatal(err)
	}
	if w := d.do("GET", "/page/main/index", d.active, nil); w.Code != http.StatusOK {
		t.Errorf("a session with no file: %d", w.Code)
	}
}

// A file no sign-out can have left, and a .zone that is a link to nowhere,
// say nothing about who signed out.
func TestAnOddSignOutsFileIsUnread(t *testing.T) {
	d := newUnreadSignOuts(t)
	serverStateStderr(t, func() {
		for _, text := range []string{"", "{", "[]", `{"an-id": 1}`, `{"an-id": null}`} {
			d.damage(text)
			d.refused("a file that says "+text, d.do("GET", "/page/main/index", d.active, nil))
		}
		if err := os.Remove(d.path); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(d.path, 0o700); err != nil {
			t.Fatal(err)
		}
		d.refused("a folder in its place", d.do("GET", "/page/main/index", d.active, nil))

		zone := filepath.Dir(d.path)
		if err := os.Rename(zone, zone+"-away"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(zone+"-gone", zone); err != nil {
			t.Fatal(err)
		}
		d.refused("a .zone that leads nowhere", d.do("GET", "/page/main/index", d.active, nil))
	})
}

// A wiki where no one signed out yet lets its sessions in, however its
// folders lie: no .zone yet, a .zone that is a link to a folder, a wiki
// folder that is a link itself. The list is found through the links too.
func TestAWikiWhereNoOneSignedOutLetsSessionsIn(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, folder := range []string{"new", "linked", "elsewhere"} {
		if err := os.Mkdir(filepath.Join(dir, folder), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for link, to := range map[string]string{"linked/.zone": "../elsewhere", "data": "linked"} {
		if err := os.Symlink(to, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	for _, zone := range []string{"new/.zone", "linked/.zone", "data/.zone"} {
		if list, err := readSignedOut(filepath.Join(dir, zone, "signed-out")); err != nil || len(list) != 0 {
			t.Errorf("%s with no list: %v %v", zone, list, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "elsewhere", "signed-out"), []byte(`{"an-id": "2026-01-02T03:04:05Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, zone := range []string{"linked/.zone", "data/.zone"} {
		if list, err := readSignedOut(filepath.Join(dir, zone, "signed-out")); err != nil || len(list) != 1 {
			t.Errorf("%s with a list: %v %v", zone, list, err)
		}
	}
}

// On a public wiki a cookie that can't be judged is refused as well, not
// shown the visitor's view; what carries no session goes on.
func TestWhatNeedsNoSessionGoesOnWhileTheSignOutsCantBeRead(t *testing.T) {
	d := newUnreadSignOuts(t)
	d.sv.wk.Store.Settings().Users["alice"].MCPToken = people.HashToken("hers")
	d.sv.wk.Store.Cfg.Public = store.PublicView
	d.damage("not json")
	serverStateStderr(t, func() {
		d.refused("a public page with a session", d.do("GET", "/page/main/index", d.active, nil))
		if w := d.do("GET", "/page/main/index", nil, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "zebrafinch") {
			t.Errorf("a public page without one: %d", w.Code)
		}
		forged := *d.active
		forged.Value += "x"
		if w := d.do("GET", "/page/main/index", &forged, nil); w.Code != http.StatusOK {
			t.Errorf("a public page with a cookie Zonewiki never signed: %d", w.Code)
		}
		if w := d.do("GET", "/api/health", d.active, nil); w.Code != http.StatusOK {
			t.Errorf("the health check: %d", w.Code)
		}
		r := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read_page","arguments":{"slug":"main/index"}}}`))
		r.Host = "localhost:5080"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer hers")
		w := httptest.NewRecorder()
		d.h.ServeHTTP(w, r)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "zebrafinch") {
			t.Errorf("an assistant's token: %d %.300s", w.Code, w.Body)
		}
	})
}

// The sign-in page still shows, with a session's cookie too, and signing
// in leads to the refusal, not round to the sign-in page again. Signing out
// ends the session here and still does once the file can be read; the log
// says that it wasn't written.
func TestSigningInAndOutWhileTheSignOutsCantBeRead(t *testing.T) {
	d := newUnreadSignOuts(t)
	d.sv.wk.Store.Settings().Users["alice"].PasswordHash = people.HashPassword("alice-pw")
	in := gateSession(t, d.sv.wk, "alice")
	out := gateSession(t, d.sv.wk, "alice")
	was := d.damage("not json")
	logged := serverStateStderr(t, func() {
		if w := d.do("GET", "/login", in, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `name="password"`) {
			t.Errorf("the sign-in page: %d", w.Code)
		}
		w := d.do("POST", "/login", nil, url.Values{"username": {"alice"}, "password": {"alice-pw"}})
		made := setupCookie(w)
		if w.Code != http.StatusFound || made == nil {
			t.Fatalf("signing in: %d", w.Code)
		}
		d.refused("the page after signing in", d.do("GET", w.Header().Get("Location"), made, nil))

		d.toLogin("signing out", d.do("POST", "/logout", out, nil))
		d.toLogin("the session just signed out", d.do("GET", "/", out, nil))
		if b, err := os.ReadFile(d.path); err != nil || string(b) != "not json" {
			t.Errorf("the unread file was written: %q %v", b, err)
		}
		d.write(was)
		if w := d.do("GET", "/page/main/index", in, nil); w.Code != http.StatusOK {
			t.Errorf("a session, the file mended: %d", w.Code)
		}
		d.toLogin("the session signed out meanwhile, the file mended", d.do("GET", "/", out, nil))
		d.toLogin("the one signed out before", d.do("GET", "/", d.ended, nil))
	})
	if !strings.Contains(logged, "not written") {
		t.Errorf("the log doesn't say the sign-out wasn't written: %s", logged)
	}
}

// The other doors that ask for a session of their own accord refuse it the
// same way: the forms for whoever has none, and the first-run page of a
// wiki with a password, which names no one on a session it can't judge.
func TestTheFormsRefuseASessionWhileTheSignOutsCantBeRead(t *testing.T) {
	d := newUnreadSignOuts(t)
	s := d.sv.wk.Store.Settings()
	s.Users["alice"].Email, s.SignupDomains = "alice@example.org", []string{"example.org"}
	s.BaseURL, d.sv.wk.Spaces.Cfg.Signup = "https://wiki.example.org", true
	d.sv.wk.Spaces.Cfg.Mail.Spool = true
	d.damage("not json")
	serverStateStderr(t, func() {
		for _, path := range []string{"/password/forgot", "/signup"} {
			d.refused(path, d.do("GET", path, d.active, nil))
			if w := d.do("GET", path, nil, nil); w.Code != http.StatusOK {
				t.Errorf("%s without a session: %d", path, w.Code)
			}
		}
	})

	_, sv, h, cookie := gateWikiPassword(t)
	d = &unreadSignOuts{t: t, sv: sv, h: h, path: sv.signedOutPath()}
	if err := sv.signOut("another"); err != nil {
		t.Fatal(err)
	}
	d.damage("not json")
	serverStateStderr(t, func() {
		d.refused("/setup", d.do("GET", "/setup", cookie, nil))
		d.refused("naming the wiki", d.do("POST", "/setup", cookie, setupAlice))
	})
}

// A session that can't be judged any more once a slow form has come: the
// report isn't mailed, and the wiki isn't named.
func TestAFormUnderWayIsRefusedOnceTheSignOutsCantBeRead(t *testing.T) {
	a := newReportAsker(t, reportWiki(t))
	d := &unreadSignOuts{t: t, sv: web(a.wk), path: a.wk.Store.StatePath("signed-out")}
	if err := d.sv.signOut("another"); err != nil {
		t.Fatal(err)
	}
	a.h = d.sv.NewHandler()
	body, kind := reportFormBody(t, "text", "It broke", "reply", "ed@example.org")
	r := httptest.NewRequest("POST", "/api/report", &reportBody{body, func() { d.damage("not json") }})
	r.Header.Set("Content-Type", kind)
	r.Header.Set(pageUserHeader, "ed") // the route alone reads the form
	serverStateStderr(t, func() { d.refused("a report", a.do(r, "ed")) })
	if n := len(a.mails()); n != 0 {
		t.Errorf("%d reports mailed", n)
	}

	wk, sv, _, cookie := gateWikiPassword(t)
	d = &unreadSignOuts{t: t, sv: sv, path: sv.signedOutPath()}
	if err := sv.signOut("another"); err != nil {
		t.Fatal(err)
	}
	d.damage("not json")
	r = httptest.NewRequest("POST", "/setup", nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	serverStateStderr(t, func() {
		if !sv.setLogin(w, r, &setupView{}, "alice", "alice-pw-1") {
			t.Error("naming the wiki isn't answered")
		}
	})
	d.refused("naming the wiki", w)
	if wk.Store.Settings().Users != nil {
		t.Error("the wiki was named")
	}
}
