package web

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

func TestWrongPasswordsSlowTheGuesserDown(t *testing.T) {
	t.Parallel()
	wk := wiki.NewWiki()
	at := wikitest.Clock(t, wk, time.Unix(1_000_000, 0))
	th := store.NewThrottle()
	for range 5 {
		if th.Wait(wk.Store, "x", "alice") != 0 {
			t.Fatal("waits before 5 failures")
		}
		th.Failed(wk.Store, "x", "alice")
	}
	if w := th.Wait(wk.Store, "x", "alice"); w != time.Minute || waitMessage(w) != "Too many wrong attempts. Try again in 1 minute." {
		t.Fatalf("wait %v", w)
	}
	*at = at.Add(61 * time.Second)
	if th.Wait(wk.Store, "x", "alice") != 0 {
		t.Fatal("still waits after a minute")
	}
	th.Failed(wk.Store, "x", "alice") // the 6th: 2 minutes now
	if w := th.Wait(wk.Store, "x", "alice"); w != 2*time.Minute || !strings.Contains(waitMessage(w), "2 minutes") {
		t.Fatalf("wait %v", w)
	}
	th.Succeeded("x", "alice") // a success forgets the failures
	if th.Wait(wk.Store, "x", "alice") != 0 {
		t.Fatal("a success didn't clear")
	}
}

func TestNetwork(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"203.0.113.9": "203.0.113.9", "2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64", "2001:db8:1:2::1": "2001:db8:1:2::/64",
		"::ffff:203.0.113.9": "::ffff:203.0.113.9", "fe80::1%eth0": "fe80::/64", "not an address": "not an address",
	} {
		if got := network(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

// A redirect goes only to a path of Zonewiki's own (the login's next,
// Delete's): not to one a browser reads as another site's, after it drops
// tabs and line breaks from the address and reads a backslash as a slash.
func TestIsLocalPath(t *testing.T) {
	t.Parallel()
	for _, u := range []string{"/", "/page/foo", "/page/a-b?x=1#h", "/oauth/authorize?client_id=x&state=%20"} {
		if !isLocalPath(u) {
			t.Errorf("%q isn't local", u)
		}
	}
	for _, u := range []string{"", "page/foo", "//evil.example", "/\\evil.example", "https://evil.example",
		"/\t/evil.example", "/\n/evil.example", "/\r/evil.example", "/ /evil.example", "/\u00a0/evil.example",
		"/x\\..\\evil", "/\x7f/evil.example", "/\x00"} {
		if isLocalPath(u) {
			t.Errorf("%q is local", u)
		}
	}
}

func TestClientKey(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWiki(t, "")
	for _, c := range []struct{ remote, forwarded, want string }{
		{"8.8.8.8:1234", "10.0.0.1", "8.8.8.8"},           // a client on the internet can't pick its own key
		{"10.0.0.2:1234", "1.1.1.1", "10.0.0.2"},          // nor one on the LAN: no proxy of the settings'
		{"127.0.0.1:1234", "1.1.1.1, 9.9.9.9", "9.9.9.9"}, // a proxy: the last entry is the one it added
		{"127.0.0.1:1234", "", "127.0.0.1"},
		{"[::1]:1234", "203.0.113.9", "203.0.113.9"},
		// An entry with a port is its address: the port would make each
		// connection a client of its own.
		{"127.0.0.1:1234", "203.0.113.9:4711", "203.0.113.9"},
		{"127.0.0.1:1234", "[2001:db8:1:2::9]:4711", "2001:db8:1:2::/64"},
		{"127.0.0.1:1234", "[2001:db8:1:2::9]", "2001:db8:1:2::/64"},
		{"127.0.0.1:1234", "::ffff:203.0.113.9", "203.0.113.9"},
		// One that is no address is the hop's that appended it, not the
		// next one to the left, which the client wrote.
		{"127.0.0.1:1234", "203.0.113.9, unknown", "127.0.0.1"},
		{"127.0.0.1:1234", "made-up-" + store.Itoa(int(time.Now().UnixNano())), "127.0.0.1"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.forwarded != "" {
			r.Header.Set("X-Forwarded-For", c.forwarded)
		}
		if got := web(wk).clientKey(r); got != c.want {
			t.Errorf("%v: %q", c, got)
		}
	}
	// A proxy in a container network, and one in front of it.
	wk, _ = wikitest.ConfigWiki(t, "trusted-proxies = 172.16.0.0/12, 192.168.1.5\n")
	for _, c := range []struct{ remote, forwarded, want string }{
		{"172.17.0.1:1234", "203.0.113.9", "203.0.113.9"},
		{"172.17.0.1:1234", "6.6.6.6, 203.0.113.9, 192.168.1.5", "203.0.113.9"},
		{"172.17.0.1:1234", "6.6.6.6, unknown, 192.168.1.5", "192.168.1.5"},
		{"127.0.0.1:1234", "203.0.113.9", "127.0.0.1"}, // loopback isn't trusted once the setting is
		{"10.0.0.2:1234", "1.1.1.1", "10.0.0.2"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.forwarded != "" {
			r.Header.Set("X-Forwarded-For", c.forwarded)
		}
		if got := web(wk).clientKey(r); got != c.want {
			t.Errorf("%v: %q", c, got)
		}
	}
	// A proxy that adds a line of its own after the client's (HAProxy's
	// forwardfor): the client's line is no key it may pick.
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "172.17.0.1:1234"
	r.Header.Add("X-Forwarded-For", "6.6.6.6")
	r.Header.Add("X-Forwarded-For", "203.0.113.9")
	if got := web(wk).clientKey(r); got != "203.0.113.9" {
		t.Errorf("two lines: %q", got)
	}
}

// A refused host and an untrusted forwarder are told to the log once each
// for as long as the server runs, not at every request.
func TestTheServerSaysARefusedHostAndAForwarderOnce(t *testing.T) {
	wk := wikitest.New(t, nil)
	sv := web(wk)
	logged := serverStateStderr(t, func() {
		for range 3 {
			sv.hostRefused(httptest.NewRecorder(), "nas.local:5000")
			sv.untrustedForwarder(netip.MustParseAddr("172.17.0.1"))
		}
		sv.hostRefused(httptest.NewRecorder(), "other.local")
	})
	if n := strings.Count(logged, `refused a request for host "nas.local"`); n != 1 {
		t.Errorf("a refused host told %d times:\n%s", n, logged)
	}
	if n := strings.Count(logged, `refused a request for host "other.local"`); n != 1 {
		t.Errorf("another refused host told %d times:\n%s", n, logged)
	}
	if n := strings.Count(logged, "requests from 172.17.0.1 carry X-Forwarded-For"); n != 1 {
		t.Errorf("an untrusted forwarder told %d times:\n%s", n, logged)
	}
}

// serverStateStderr: what f writes on standard error, Zonewiki's log
// among it. It swaps os.Stderr, the process's: never from a test that runs
// in parallel.
func serverStateStderr(t *testing.T, f func()) string {
	t.Helper()
	plaintest.Alone(t)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stderr
	os.Stderr = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	f()
	os.Stderr = was
	w.Close()
	return <-done
}

func TestSigningOut(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	sv := web(wk) // its sign-outs are kept by the server: one for the whole test
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	at := wikitest.Clock(t, wk, time.Unix(1_000_000, 0))
	cookieOf := func(w *httptest.ResponseRecorder) string { return w.Result().Cookies()[0].Value }
	w := httptest.NewRecorder()
	sv.setSession(w, httptest.NewRequest("GET", "/", nil), "")
	first := cookieOf(w)
	w = httptest.NewRecorder()
	sv.setSession(w, httptest.NewRequest("GET", "/", nil), "")
	other := cookieOf(w)

	// Renewed, it is still the same session: signing out the renewed
	// cookie ends the old copy too, and the other session goes on.
	*at = at.Add(2 * 24 * time.Hour)
	w = httptest.NewRecorder()
	sv.renewSession(w, withCookie(first))
	renewed := cookieOf(w)
	if renewed == first {
		t.Fatal("not renewed")
	}
	sv.logout(httptest.NewRecorder(), withCookie(renewed))
	for _, c := range []string{first, renewed} {
		if _, ok, _, _ := sv.signedIn(wk.Store.Settings(), withCookie(c)); ok {
			t.Fatal("a signed-out session passes")
		}
	}
	if _, ok, _, _ := sv.signedIn(wk.Store.Settings(), withCookie(other)); !ok {
		t.Fatal("another session was signed out with it")
	}

	// Read again from the file (a restart).
	sv.signedOut.until = nil
	if _, ok, _, _ := sv.signedIn(wk.Store.Settings(), withCookie(first)); ok {
		t.Fatal("forgotten with a restart")
	}

	// Kept until no cookie of the session can be valid, then dropped.
	*at = at.Add(sessionLifetime + time.Hour)
	sv.logout(httptest.NewRecorder(), withCookie(other))
	if len(sv.signedOut.until) != 1 {
		t.Fatalf("kept %d, want only the one just signed out", len(sv.signedOut.until))
	}

	// A session without an id is none: it couldn't be signed out.
	raw, _ := json.Marshal(session{Auth: true, Issued: wk.Store.Now().Unix(), Pw: sv.passwordStamp(wk.Store.Settings(), "")})
	payload := base64.RawURLEncoding.EncodeToString(raw)
	if _, ok, _, _ := sv.signedIn(wk.Store.Settings(), withCookie(payload+"."+sv.sign(payload))); ok {
		t.Fatal("a session without an id passes")
	}
}

func TestSession(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	at := wikitest.Clock(t, wk, time.Unix(1_000_000, 0))
	w := httptest.NewRecorder()
	web(wk).setSession(w, httptest.NewRequest("GET", "/", nil), "")
	cookie := w.Result().Cookies()[0]
	if user, ok, renew, _ := web(wk).signedIn(wk.Store.Settings(), withCookie(cookie.Value)); !ok || renew || user != "" {
		t.Fatal("a fresh session isn't valid")
	}
	if _, ok, _, _ := web(wk).signedIn(wk.Store.Settings(), withCookie(cookie.Value+"x")); ok {
		t.Fatal("a forged signature passes")
	}
	wk.SessionKey = []byte(strings.Repeat("o", 64))
	if _, ok, _, _ := web(wk).signedIn(wk.Store.Settings(), withCookie(cookie.Value)); ok {
		t.Fatal("another key's session passes")
	}
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	*at = at.Add(2 * 24 * time.Hour)
	if _, ok, renew, _ := web(wk).signedIn(wk.Store.Settings(), withCookie(cookie.Value)); !ok || !renew {
		t.Fatal("an older session isn't renewed")
	}
	*at = at.Add(30 * 24 * time.Hour)
	if _, ok, _, _ := web(wk).signedIn(wk.Store.Settings(), withCookie(cookie.Value)); ok {
		t.Fatal("an expired session passes")
	}
}

func withCookie(value string) *http.Request {
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&http.Cookie{Name: "session", Value: value})
	return r
}

// Over https the session cookie is __Host-session, which the browser takes
// only from a secure origin of this very host: a page on http:// of the
// host or a sibling subdomain can't plant one. A signed value under the
// other scheme's name is no session, either way round.
func TestTheSessionCookieIsNamedForTheScheme(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	request := func(https bool) *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		if https {
			r.Header.Set("X-Forwarded-Proto", "https")
		}
		return r
	}
	named := func(w *httptest.ResponseRecorder, name string) *http.Cookie {
		for _, c := range w.Result().Cookies() {
			if c.Name == name {
				return c
			}
		}
		t.Fatalf("no cookie %s in %v", name, w.Header()["Set-Cookie"])
		return nil
	}
	for _, https := range []bool{true, false} {
		name, other := "session", "__Host-session"
		if https {
			name, other = other, name
		}
		w := httptest.NewRecorder()
		web(wk).setSession(w, request(https), "")
		c := named(w, name)
		if c.Secure != https || c.Path != "/" || c.Domain != "" {
			t.Errorf("https %v: written %s: Secure %v, Path %q, Domain %q", https, name, c.Secure, c.Path, c.Domain)
		}
		for _, sent := range []string{name, other} {
			r := request(https)
			r.AddCookie(&http.Cookie{Name: sent, Value: c.Value})
			if _, ok := web(wk).readSession(r); ok != (sent == name) {
				t.Errorf("https %v: a session under %s read: %v", https, sent, ok)
			}
		}
		w = httptest.NewRecorder()
		clearSession(w, request(https))
		c = named(w, name)
		if c.MaxAge >= 0 || c.Secure != https || c.Path != "/" || c.Domain != "" {
			t.Errorf("https %v: cleared %s: MaxAge %d, Secure %v, Path %q, Domain %q", https, name, c.MaxAge, c.Secure, c.Path, c.Domain)
		}
	}
}

// A session names its user; it is valid only while that user is in
// the settings, and a user's session is no good without users (nor the other
// way round).
func TestUserSession(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	session := func(user string) string {
		w := httptest.NewRecorder()
		web(wk).setSession(w, httptest.NewRequest("GET", "/", nil), user)
		return w.Result().Cookies()[0].Value
	}
	alice, anyone := session("alice"), session("")
	if _, ok, _, _ := web(wk).signedIn(wk.Store.Settings(), withCookie(alice)); ok {
		t.Error("a user's session passes without users")
	}
	wk.Store.Settings().Users = map[string]*wiki.User{"alice": {Name: "alice"}, "bob": {Name: "bob"}}
	if user, ok, _, _ := web(wk).signedIn(wk.Store.Settings(), withCookie(alice)); !ok || user != "alice" {
		t.Errorf("alice's session: %q %v", user, ok)
	}
	if _, ok, _, _ := web(wk).signedIn(wk.Store.Settings(), withCookie(anyone)); ok {
		t.Error("a password session passes with users")
	}
	// A new password ends the sessions of the old one, the same password
	// set again too (a new salt); the other users' stay.
	bob := session("bob")
	wk.Store.Settings().Users["alice"].PasswordHash = people.HashPassword("pw")
	alice = session("alice")
	wk.Store.Settings().Users["alice"] = &wiki.User{Name: "alice", PasswordHash: people.HashPassword("pw")}
	if _, ok, _, _ := web(wk).signedIn(wk.Store.Settings(), withCookie(alice)); ok {
		t.Error("a session of the old password passes")
	}
	if _, ok, _, _ := web(wk).signedIn(wk.Store.Settings(), withCookie(bob)); !ok {
		t.Error("another user's session ended")
	}
	alice = session("alice")
	delete(wk.Store.Settings().Users, "alice")
	if _, ok, _, _ := web(wk).signedIn(wk.Store.Settings(), withCookie(alice)); ok {
		t.Error("a removed user's session passes")
	}
	wk.Store.Settings().Users["alice"] = &wiki.User{Name: "alice"}
	if _, ok, _, _ := web(wk).signedIn(wk.Store.Settings(), withCookie(alice)); ok {
		t.Error("a user removed and added again has their old sessions")
	}
	// The wiki's password likewise.
	wk.Store.Settings().Users, wk.Store.Settings().PasswordHash = nil, people.HashPassword("pw")
	anyone = session("")
	wk.Store.Settings().PasswordHash = people.HashPassword("new")
	if _, ok, _, _ := web(wk).signedIn(wk.Store.Settings(), withCookie(anyone)); ok {
		t.Error("a session of the wiki's old password passes")
	}
}

// A sign-out after the file couldn't be read doesn't write the emptied
// list over the file: the earlier sign-outs stay in it.
func TestASignOutAfterAnUnreadableLoadKeepsTheEarlierOnes(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	sv := web(wk) // its sign-outs are kept by the server: one for the whole test
	wikitest.Clock(t, wk, time.Unix(1_000_000, 0))
	path := wk.Store.StatePath("signed-out")
	if err := sv.signOut("a"); err != nil {
		t.Fatal(err)
	}
	kept, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	// Unreadable at load (tests run as root: invalid JSON, not chmod).
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	sv.signedOut.until = nil
	if _, err := sv.isSignedOut("a"); err == nil {
		t.Fatal("an unreadable list says who is signed out")
	}
	if err := sv.signOut("b"); err == nil {
		t.Fatal("a sign-out over an unreadable file says nothing")
	}
	if b, _ := os.ReadFile(path); string(b) != "not json" {
		t.Fatalf("the unreadable file was overwritten: %q", b)
	}
	if out, err := sv.isSignedOut("b"); !out || err != nil {
		t.Fatal("the session not written goes on in this process")
	}

	// Readable again: the next sign-out keeps the earlier ones and the new.
	if err := os.WriteFile(path, kept, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := sv.signOut("c"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	var onDisk map[string]time.Time
	if err := json.Unmarshal(b, &onDisk); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b", "c"} {
		if _, ok := onDisk[id]; !ok {
			t.Fatalf("%s is missing from the file: %s", id, b)
		}
	}

	// The later end of one both here and in the file is the one kept.
	later := onDisk["a"].Add(time.Hour)
	onDisk["a"] = later
	b, _ = json.Marshal(onDisk)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := sv.signOut("d"); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(path)
	onDisk = nil
	if err := json.Unmarshal(b, &onDisk); err != nil || !onDisk["a"].Equal(later) {
		t.Fatalf("a ends at %v, not the later %v (%v)", onDisk["a"], later, err)
	}

	// A file that says null is unreadable too, not an empty list.
	if err := os.WriteFile(path, []byte("null"), 0o600); err != nil {
		t.Fatal(err)
	}
	sv.signedOut.until = nil
	if err := sv.signOut("e"); err == nil {
		t.Fatal("a sign-out over a null file says nothing")
	}
	if b, _ := os.ReadFile(path); string(b) != "null" {
		t.Fatalf("the null file was overwritten: %q", b)
	}
}

// A sign-out that couldn't be written ends the session for every request
// the same server answers: signedIn asks the server's own list, not one
// read again from the file.
func TestAnUnwrittenSignOutEndsTheSessionOnThisServer(t *testing.T) {
	wk := wikitest.New(t, nil)
	sv := web(wk)
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	wikitest.Clock(t, wk, time.Unix(1_000_000, 0))
	w := httptest.NewRecorder()
	sv.setSession(w, httptest.NewRequest("GET", "/", nil), "")
	cookie := w.Result().Cookies()[0].Value
	path := wk.Store.StatePath("signed-out")
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	serverStateStderr(t, func() { sv.logout(httptest.NewRecorder(), withCookie(cookie)) })
	if _, ok, _, _ := sv.signedIn(wk.Store.Settings(), withCookie(cookie)); ok {
		t.Fatal("a sign-out not written lets the session in on the same server")
	}
}

// A login reached on a wiki with no users and no password of its own (the
// setup gate lets none through; only settings changed under a request
// could) refuses whatever is typed: no session, and no answer that reads
// as "signed in, go home".
func TestALoginWithoutUsersOrPasswordRefuses(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	s := wk.Store.Settings()
	s.Users, s.PasswordHash = nil, ""
	for _, pw := range []string{"", "anything"} {
		r := httptest.NewRequest("POST", "/login", strings.NewReader(url.Values{"password": {pw}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.RemoteAddr = "203.0.113.9:1"
		w := httptest.NewRecorder()
		web(wk).login(w, r)
		if c := setupCookie(w); c != nil || w.Code == http.StatusFound || !strings.Contains(w.Body.String(), "Incorrect password.") {
			t.Errorf("password %q: %d to %q, cookie %v", pw, w.Code, w.Header().Get("Location"), c)
		}
	}
}

// A signed-out page (the login's) names no space: its frame is no one's,
// so a wiki that isn't public doesn't tell whoever reaches it what its
// main space is called (the search's Where, made for who is in it).
func TestASignedOutPageNamesNoSpace(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	if err := wk.Spaces.SpaceTitleOnHost("main", "Secret Board"); err != nil {
		t.Fatal(err)
	}
	w := gatesDo(t, web(wk).NewHandler(), "GET", "localhost:5080", "/login", nil, nil)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "Secret Board") {
		t.Errorf("/login: %d, names the main space: %v", w.Code, strings.Contains(w.Body.String(), "Secret Board"))
	}
	if strings.Contains(w.Body.String(), `id="modal-where"`) {
		t.Error("/login draws the search's Where menu, with no main space to name")
	}
}
