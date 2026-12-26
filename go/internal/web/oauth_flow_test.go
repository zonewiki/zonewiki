package web

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The OAuth routes end to end, through the handler a request meets: what
// each refuses, and what a client gets when nothing is wrong.

const (
	oauthFlowHost     = "localhost:5000"
	oauthFlowCallback = "https://client.example/cb"
	oauthFlowVerifier = "verifier-verifier-verifier-verifier-verifier" // 44 characters
	oauthFlowResource = "http://" + oauthFlowHost + "/mcp"
)

// oauthFlowSetup: a wiki of alice and bob (an admin), its server and
// handler, alice's session, and a client registered for oauthFlowCallback.
func oauthFlowSetup(t *testing.T) (*wiki.Wiki, *Server, http.Handler, *http.Cookie, string) {
	t.Helper()
	wk := raceWiki(t)
	sv := web(wk)
	return wk, sv, sv.NewHandler(), gateSession(t, wk, "alice"),
		oauthClient{Name: "C", Redirects: []string{oauthFlowCallback}}.id(sv)
}

// oauthFlowDo sends one request from addr (each throttle counts by it),
// with the session cookie if one is given, a form as its body.
func oauthFlowDo(h http.Handler, method, target, addr string, cookie *http.Cookie, form url.Values) *httptest.ResponseRecorder {
	body := ""
	if form != nil {
		body = form.Encode()
	}
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Host, req.RemoteAddr = oauthFlowHost, addr+":1234"
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func oauthFlowChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// oauthFlowAsk: an authorization request as a client sends it.
func oauthFlowAsk(clientID string) url.Values {
	return url.Values{"client_id": {clientID}, "redirect_uri": {oauthFlowCallback}, "state": {"st8"},
		"response_type": {"code"}, "code_challenge": {oauthFlowChallenge(oauthFlowVerifier)},
		"code_challenge_method": {"S256"}, "resource": {oauthFlowResource}}
}

// oauthFlowAnswer: the question's form as the browser sends it, answered with
// password: everything ticked, and may as it comes checked.
func oauthFlowAnswer(clientID, answer, password string) url.Values {
	q := oauthFlowAsk(clientID)
	q.Set("may", "write")
	q.Set("see-spaces", "all")
	q["see"] = []string{"space:main", "private"}
	q.Set("answer", answer)
	q.Set("password", password)
	return q
}

// oauthFlowCode: a code alice allowed for clientID, as the Allow answer
// makes it.
func oauthFlowCode(sv *Server, clientID string) string {
	return oauthFlowCodeOf(sv, "alice", clientID)
}

func oauthFlowCodeOf(sv *Server, user, clientID string) string {
	return sv.newCode(access.AuthCode{User: user, Client: "C", ClientHash: people.HashToken(clientID),
		RedirectURI: oauthFlowCallback, RedirectHost: "client.example", Challenge: oauthFlowChallenge(oauthFlowVerifier),
		Stamp: sv.passwordStamp(sv.wk.Store.Settings(), user)})
}

// oauthFlowExchange: the token request for code.
func oauthFlowExchange(clientID, code string) url.Values {
	return url.Values{"grant_type": {"authorization_code"}, "code": {code}, "client_id": {clientID},
		"redirect_uri": {oauthFlowCallback}, "code_verifier": {oauthFlowVerifier}, "resource": {oauthFlowResource}}
}

func oauthFlowJSON(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("not JSON (%d): %.300s", w.Code, w.Body)
	}
	return got
}

// oauthFlowCodes: how many codes were made.
func oauthFlowCodes(wk *wiki.Wiki) int {
	wk.Access.AuthCodes.Lock()
	defer wk.Access.AuthCodes.Unlock()
	return len(wk.Access.AuthCodes.ByHash)
}

// What /oauth/authorize refuses before it asks: a page, never a redirect
// to an address the client didn't register; a request the client got
// wrong is answered on the page with the way back, carrying the error.
func TestOAuthFlowAuthorizeRefusesBadRequests(t *testing.T) {
	t.Parallel()
	wk, sv, h, alice, clientID := oauthFlowSetup(t)
	other := oauthClient{Name: "D", Redirects: []string{"https://other.example/cb"}}.id(sv)
	for _, c := range []struct {
		name, key, value string
		says             string // in the page
	}{
		{"unknown client", "client_id", "zc1.e30.forged", "names no client"},
		{"another client's id", "client_id", other, "its answer at an address"},
		{"redirect not registered", "redirect_uri", "https://evil.example/cb", "its answer at an address"},
		{"a longer path", "redirect_uri", oauthFlowCallback + "/more", "its answer at an address"},
		{"a host that begins alike", "redirect_uri", "https://client.example.evil.example/cb", "its answer at an address"},
		{"no redirect", "redirect_uri", "", "its answer at an address"},
		{"response_type token", "response_type", "token", "error=unsupported_response_type"},
		{"no challenge", "code_challenge", "", "error=invalid_request"},
		{"short challenge", "code_challenge", "abc", "error=invalid_request"},
		{"plain challenge", "code_challenge_method", "plain", "error=invalid_request"},
		{"another resource", "resource", "https://elsewhere.example/mcp", "error=invalid_target"},
	} {
		q := oauthFlowAsk(clientID)
		q.Set(c.key, c.value)
		for _, method := range []string{"GET", "POST"} {
			var w *httptest.ResponseRecorder
			if method == "GET" {
				w = oauthFlowDo(h, "GET", "/oauth/authorize?"+q.Encode(), "192.0.2.1", alice, nil)
			} else {
				q = oauthFlowAnswer(clientID, "allow", "alice-pw")
				q.Set(c.key, c.value)
				w = oauthFlowDo(h, "POST", "/oauth/authorize", "192.0.2.1", alice, q)
			}
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), c.says) {
				t.Errorf("%s (%s): %d, want 400 saying %q: %.300s", c.name, method, w.Code, c.says, w.Body)
			}
			if w.Header().Get("Location") != "" || w.Header().Get("Refresh") != "" {
				t.Errorf("%s (%s): sent on: %v", c.name, method, w.Header())
			}
			if strings.Contains(w.Body.String(), "evil.example") {
				t.Errorf("%s (%s): the page names the address", c.name, method)
			}
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("%s (%s): stored", c.name, method)
			}
		}
	}
	if n := oauthFlowCodes(wk); n != 0 {
		t.Errorf("%d codes made", n)
	}
	// Signed out: the login first, nothing asked.
	if w := oauthFlowDo(h, "GET", "/oauth/authorize?"+oauthFlowAsk(clientID).Encode(), "192.0.2.1", nil, nil); w.Code != http.StatusFound ||
		!strings.HasPrefix(w.Header().Get("Location"), "/login") {
		t.Errorf("signed out: %d %v", w.Code, w.Header())
	}
}

// Allow, Deny and what stands between: a space not hers and a wrong
// password allow nothing, and a guesser is slowed down; Allow makes a
// code bound to her, the client, its redirect and challenge, sent on as
// a page with Refresh.
func TestOAuthFlowAuthorizeAnswers(t *testing.T) {
	t.Parallel()
	wk, _, h, alice, clientID := oauthFlowSetup(t)
	ask := func(edit func(q url.Values)) *httptest.ResponseRecorder {
		q := oauthFlowAnswer(clientID, "allow", "alice-pw")
		edit(q)
		return oauthFlowDo(h, "POST", "/oauth/authorize", "192.0.2.2", alice, q)
	}
	if w := oauthFlowDo(h, "GET", "/oauth/authorize?"+oauthFlowAsk(clientID).Encode(), "192.0.2.2", alice, nil); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), "client.example") || w.Header().Get("Refresh") != "" {
		t.Errorf("asked: %d %v %.300s", w.Code, w.Header(), w.Body)
	}
	w := ask(func(q url.Values) { q.Set("answer", "deny") })
	if back := w.Header().Get("Refresh"); w.Code != http.StatusOK ||
		!strings.Contains(back, "url="+oauthFlowCallback+"?") || !strings.Contains(back, "error=access_denied") || strings.Contains(back, "code=") {
		t.Errorf("denied: %d, Refresh %q", w.Code, back)
	}
	if w := ask(func(q url.Values) { q.Set("see-spaces", "some"); q["see"] = []string{"space:hr"} }); w.Code != http.StatusForbidden ||
		w.Header().Get("Refresh") != "" {
		t.Errorf("a space not hers: %d %v", w.Code, w.Header())
	}
	if w := ask(func(q url.Values) { q.Set("password", "wrong") }); w.Code != http.StatusForbidden ||
		!strings.Contains(w.Body.String(), "Incorrect password") || w.Header().Get("Refresh") != "" {
		t.Errorf("wrong password: %d %v", w.Code, w.Header())
	}
	// Asked again, the form keeps which spaces were chosen.
	if w := ask(func(q url.Values) { q.Set("password", "wrong"); q.Set("see-spaces", "some") }); !strings.Contains(w.Body.String(), `value="some" checked`) {
		t.Errorf("asked again: %s", w.Body)
	}
	// Without see-spaces it isn't the page's form, or one from before it asked so:
	// what it sees isn't said.
	if w := ask(func(q url.Values) { q.Del("see-spaces") }); w.Code != http.StatusBadRequest || w.Body.String() != "Bad Request\n" ||
		w.Header().Get("Refresh") != "" {
		t.Errorf("without see-spaces: %d %v %.300s", w.Code, w.Header(), w.Body)
	}
	if n := oauthFlowCodes(wk); n != 0 {
		t.Fatalf("refused, yet %d codes made", n)
	}
	// Allowed.
	w = ask(func(url.Values) {})
	back := strings.TrimPrefix(w.Header().Get("Refresh"), "0; url=")
	to, err := url.Parse(back)
	if w.Code != http.StatusOK || err != nil || !strings.HasPrefix(back, oauthFlowCallback+"?") {
		t.Fatalf("allowed: %d, Refresh %q", w.Code, back)
	}
	if got := to.Query(); got.Get("state") != "st8" || got.Get("iss") != "http://"+oauthFlowHost || got.Get("code") == "" {
		t.Errorf("answer: %v", got)
	}
	wk.Access.AuthCodes.Lock()
	c, found := wk.Access.AuthCodes.ByHash[people.HashToken(to.Query().Get("code"))]
	wk.Access.AuthCodes.Unlock()
	if !found || c.User != "alice" || c.Client != "C" || c.ClientHash != people.HashToken(clientID) || c.RedirectURI != oauthFlowCallback ||
		c.RedirectHost != "client.example" || c.Challenge != oauthFlowChallenge(oauthFlowVerifier) || c.Less != (access.Less{}) {
		t.Errorf("the code's request: %+v (found %v)", c, found)
	}
	// Five wrong passwords from one address, then it must wait: 429, and the
	// right password allows nothing either.
	n := oauthFlowCodes(wk)
	for i := range 5 {
		if w := oauthFlowDo(h, "POST", "/oauth/authorize", "192.0.2.3", alice,
			oauthFlowAnswer(clientID, "allow", "x")); w.Code != http.StatusForbidden {
			t.Errorf("wrong password %d: %d", i+1, w.Code)
		}
	}
	if w := oauthFlowDo(h, "POST", "/oauth/authorize", "192.0.2.3", alice,
		oauthFlowAnswer(clientID, "allow", "alice-pw")); w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "Try again in") {
		t.Errorf("throttled, right password: %d %.300s", w.Code, w.Body)
	}
	if oauthFlowCodes(wk) != n {
		t.Error("a code made while throttled")
	}
}

// /oauth/token: a code once for tokens that work, kept from caches; used
// again, refused, and the connection made with it ended. Refresh gives
// the next tokens to its own client only.
func TestOAuthFlowTokenAndCodeUsedTwice(t *testing.T) {
	t.Parallel()
	wk, sv, h, _, clientID := oauthFlowSetup(t)
	code := oauthFlowCode(sv, clientID)
	w := oauthFlowDo(h, "POST", "/oauth/token", "192.0.2.4", nil, oauthFlowExchange(clientID, code))
	got := oauthFlowJSON(t, w)
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Pragma") != "no-cache" {
		t.Fatalf("tokens: %d %v %v", w.Code, w.Header(), got)
	}
	tok, _ := got["access_token"].(string)
	refresh, _ := got["refresh_token"].(string)
	if got["token_type"] != "Bearer" || got["scope"] != oauthScope || refresh == "" {
		t.Errorf("tokens: %v", got)
	}
	if user, _, _, ok := sv.connectionUser(wk.Store.Settings(), tok); !ok || user.Name != "alice" {
		t.Fatalf("the access token: %+v %v", user, ok)
	}
	// Refresh: another client's id gets nothing; its own the next tokens.
	other := oauthClient{Name: "D", Redirects: []string{oauthFlowCallback}}.id(sv)
	refreshed := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {other}}
	if w := oauthFlowDo(h, "POST", "/oauth/token", "192.0.2.4", nil, refreshed); w.Code != http.StatusBadRequest ||
		oauthFlowJSON(t, w)["error"] != "invalid_grant" {
		t.Errorf("refreshed by another client: %d %s", w.Code, w.Body)
	}
	refreshed.Set("client_id", clientID)
	w = oauthFlowDo(h, "POST", "/oauth/token", "192.0.2.4", nil, refreshed)
	got = oauthFlowJSON(t, w)
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || got["access_token"] == tok {
		t.Fatalf("refreshed: %d %v", w.Code, got)
	}
	tok, _ = got["access_token"].(string)
	if _, _, _, ok := sv.connectionUser(wk.Store.Settings(), tok); !ok {
		t.Fatal("the refreshed access token doesn't work")
	}
	// The code again: refused, and its connection is ended.
	w = oauthFlowDo(h, "POST", "/oauth/token", "192.0.2.4", nil, oauthFlowExchange(clientID, code))
	if w.Code != http.StatusBadRequest || oauthFlowJSON(t, w)["error"] != "invalid_grant" {
		t.Errorf("the code again: %d %s", w.Code, w.Body)
	}
	if _, _, _, ok := sv.connectionUser(wk.Store.Settings(), tok); ok {
		t.Error("the connection made with a code used twice still works")
	}
	if grants, err := wk.Access.ReadGrants(); err != nil || len(grants) != 0 {
		t.Errorf("connections left: %+v %v", grants, err)
	}
}

// What /oauth/token refuses, each with its OAuth error and no tokens; a
// client that keeps failing must wait.
func TestOAuthFlowTokenRefusals(t *testing.T) {
	t.Parallel()
	wk, sv, h, _, clientID := oauthFlowSetup(t)
	at := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	wikitest.Set(t, &wk.Store.Clock, func() time.Time { return at })
	other := oauthClient{Name: "D", Redirects: []string{oauthFlowCallback, "https://client.example/other"}}.id(sv)
	for i, c := range []struct {
		name, want string
		form       func() url.Values
	}{
		{"unknown client", "invalid_client", func() url.Values {
			f := oauthFlowExchange(clientID, oauthFlowCode(sv, clientID))
			f.Set("client_id", "zc1.e30.forged")
			return f
		}},
		{"another resource", "invalid_target", func() url.Values {
			f := oauthFlowExchange(clientID, oauthFlowCode(sv, clientID))
			f.Set("resource", "https://elsewhere.example/mcp")
			return f
		}},
		{"wrong code", "invalid_grant", func() url.Values { return oauthFlowExchange(clientID, "not-a-code") }},
		{"expired code", "invalid_grant", func() url.Values {
			code := oauthFlowCode(sv, clientID)
			at = at.Add(codeLifetime)
			return oauthFlowExchange(clientID, code)
		}},
		{"another client's code", "invalid_grant", func() url.Values {
			return oauthFlowExchange(other, oauthFlowCode(sv, clientID))
		}},
		{"another redirect", "invalid_grant", func() url.Values {
			f := oauthFlowExchange(other, oauthFlowCode(sv, other))
			f.Set("redirect_uri", "https://client.example/other")
			return f
		}},
		{"wrong verifier", "invalid_grant", func() url.Values {
			f := oauthFlowExchange(clientID, oauthFlowCode(sv, clientID))
			f.Set("code_verifier", strings.Repeat("v", 43))
			return f
		}},
		{"no verifier", "invalid_grant", func() url.Values {
			f := oauthFlowExchange(clientID, oauthFlowCode(sv, clientID))
			f.Del("code_verifier")
			return f
		}},
		{"a user who can't sign in", "invalid_grant", func() url.Values {
			code := sv.newCode(access.AuthCode{User: "carol", Client: "C", ClientHash: people.HashToken(clientID),
				RedirectURI: oauthFlowCallback, Challenge: oauthFlowChallenge(oauthFlowVerifier)})
			return oauthFlowExchange(clientID, code)
		}},
		{"a refresh token that isn't", "invalid_grant", func() url.Values {
			return url.Values{"grant_type": {"refresh_token"}, "refresh_token": {"nope"}, "client_id": {clientID}}
		}},
		{"unsupported grant", "unsupported_grant_type", func() url.Values {
			f := oauthFlowExchange(clientID, oauthFlowCode(sv, clientID))
			f.Set("grant_type", "password")
			return f
		}},
	} {
		w := oauthFlowDo(h, "POST", "/oauth/token", fmt.Sprintf("198.51.100.%d", i+1), nil, c.form())
		got := oauthFlowJSON(t, w)
		if w.Code != http.StatusBadRequest || got["error"] != c.want || got["access_token"] != nil || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d %v, want 400 %s", c.name, w.Code, got, c.want)
		}
	}
	if grants, err := wk.Access.ReadGrants(); err != nil || len(grants) != 0 {
		t.Errorf("connections made: %+v %v", grants, err)
	}
	// Five wrong codes from one address, then it must wait; a right one waits too.
	for i := range 5 {
		if w := oauthFlowDo(h, "POST", "/oauth/token", "203.0.113.9", nil, oauthFlowExchange(clientID, "guess")); w.Code != http.StatusBadRequest {
			t.Errorf("wrong code %d: %d", i+1, w.Code)
		}
	}
	last := oauthFlowDo(h, "POST", "/oauth/token", "203.0.113.9", nil, oauthFlowExchange(clientID, "guess"))
	if last.Code != http.StatusTooManyRequests || last.Header().Get("Retry-After") == "" || oauthFlowJSON(t, last)["error"] != "slow_down" {
		t.Errorf("guessing: %d %v %s", last.Code, last.Header(), last.Body)
	}
	if w := oauthFlowDo(h, "POST", "/oauth/token", "203.0.113.9", nil, oauthFlowExchange(clientID, oauthFlowCode(sv, clientID))); w.Code != http.StatusTooManyRequests {
		t.Errorf("throttled, a right code: %d %s", w.Code, w.Body)
	}
}

// /oauth/register: a client id for one to ten valid redirect URIs, which
// the wiki then knows; anything else refused.
func TestOAuthFlowRegister(t *testing.T) {
	t.Parallel()
	_, sv, h, _, _ := oauthFlowSetup(t)
	send := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/oauth/register", strings.NewReader(body))
		req.Host = oauthFlowHost
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	eleven, _ := json.Marshal(map[string]any{"redirect_uris": slices.Repeat([]string{oauthFlowCallback}, 11)})
	for body, want := range map[string]string{
		"not json":             "invalid_client_metadata",
		`["a list"]`:           "invalid_client_metadata",
		`{"client_name":"X"}`:  "invalid_redirect_uri",
		`{"redirect_uris":[]}`: "invalid_redirect_uri",
		string(eleven):         "invalid_redirect_uri",
		`{"redirect_uris":["http://evil.example/cb"]}`:                  "invalid_redirect_uri",
		`{"redirect_uris":["https://a.example/cb","ftp://b.example/"]}`: "invalid_redirect_uri",
		`{"redirect_uris":["https://a.example/cb#frag"]}`:               "invalid_redirect_uri",
	} {
		if w := send(body); w.Code != http.StatusBadRequest || oauthFlowJSON(t, w)["error"] != want {
			t.Errorf("%.60s: %d %s, want %s", body, w.Code, w.Body, want)
		}
	}
	w := send(`{"client_name":"Claude","redirect_uris":["https://client.example/cb","http://127.0.0.1/cb"]}`)
	got := oauthFlowJSON(t, w)
	id, _ := got["client_id"].(string)
	c, known := sv.clientOf(id)
	if w.Code != http.StatusCreated || w.Header().Get("Cache-Control") != "no-store" || !known || c.Name != "Claude" ||
		!slices.Equal(c.Redirects, []string{"https://client.example/cb", "http://127.0.0.1/cb"}) {
		t.Errorf("registered: %d %v %+v %v", w.Code, got, c, known)
	}
	// Its id altered names no client.
	if _, known := sv.clientOf(id + "x"); known {
		t.Error("an altered client id is known")
	}
}

// /oauth/revoke: no token, 400; any token 200, whether or not it was one;
// a token sent with another client's id ends nothing; alone or with its
// own client's, it ends its connection.
func TestOAuthFlowRevoke(t *testing.T) {
	t.Parallel()
	wk, sv, h, _, clientID := oauthFlowSetup(t)
	other := oauthClient{Name: "D", Redirects: []string{oauthFlowCallback}}.id(sv)
	connect := func(user string) string {
		w := oauthFlowDo(h, "POST", "/oauth/token", "192.0.2.5", nil, oauthFlowExchange(clientID, oauthFlowCodeOf(sv, user, clientID)))
		tok, _ := oauthFlowJSON(t, w)["access_token"].(string)
		if tok == "" {
			t.Fatalf("no tokens: %d %s", w.Code, w.Body)
		}
		return tok
	}
	works := func(tok string) bool {
		_, _, _, ok := sv.connectionUser(wk.Store.Settings(), tok)
		return ok
	}
	revoke := func(form url.Values) int {
		return oauthFlowDo(h, "POST", "/oauth/revoke", "192.0.2.5", nil, form).Code
	}
	tok, bobs := connect("alice"), connect("bob")
	if w := oauthFlowDo(h, "POST", "/oauth/revoke", "192.0.2.5", nil, url.Values{"client_id": {clientID}}); w.Code != http.StatusBadRequest ||
		oauthFlowJSON(t, w)["error"] != "invalid_request" || !works(tok) {
		t.Errorf("no token: %d %s, ended %v", w.Code, w.Body, !works(tok))
	}
	if code := revoke(url.Values{"token": {"not-a-token"}}); code != http.StatusOK {
		t.Errorf("not a token: %d", code)
	}
	if code := revoke(url.Values{"token": {tok}, "client_id": {other}}); code != http.StatusOK || !works(tok) {
		t.Errorf("another client's revoke: %d, ended %v", code, !works(tok))
	}
	if code := revoke(url.Values{"token": {tok}, "client_id": {clientID}}); code != http.StatusOK || works(tok) {
		t.Errorf("its client's revoke: %d, works %v", code, works(tok))
	}
	tok = connect("alice")
	if code := revoke(url.Values{"token": {tok}}); code != http.StatusOK || works(tok) {
		t.Errorf("revoked without a client id: %d, works %v", code, works(tok))
	}
	if !works(bobs) {
		t.Error("alice's revokes ended bob's connection through the same client")
	}
}

// The metadata a client finds the routes by, at both resource addresses.
func TestOAuthFlowMetadata(t *testing.T) {
	t.Parallel()
	_, _, h, _, _ := oauthFlowSetup(t)
	for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		w := oauthFlowDo(h, "GET", path, "192.0.2.6", nil, nil)
		got := oauthFlowJSON(t, w)
		if servers, _ := got["authorization_servers"].([]any); w.Code != http.StatusOK || got["resource"] != oauthFlowResource ||
			len(servers) != 1 || servers[0] != "http://"+oauthFlowHost {
			t.Errorf("%s: %d %v", path, w.Code, got)
		}
	}
	w := oauthFlowDo(h, "GET", "/.well-known/oauth-authorization-server", "192.0.2.6", nil, nil)
	got := oauthFlowJSON(t, w)
	base := "http://" + oauthFlowHost
	if methods, _ := got["code_challenge_methods_supported"].([]any); w.Code != http.StatusOK || got["issuer"] != base ||
		got["authorization_endpoint"] != base+"/oauth/authorize" || got["token_endpoint"] != base+"/oauth/token" ||
		got["registration_endpoint"] != base+"/oauth/register" || got["revocation_endpoint"] != base+"/oauth/revoke" ||
		len(methods) != 1 || methods[0] != "S256" {
		t.Errorf("server metadata: %d %v", w.Code, got)
	}
}

// With OAuth off, every route is a 404, a code and a connection that were
// made no exception.
func TestOAuthFlowOff(t *testing.T) {
	t.Parallel()
	wk, sv, h, alice, clientID := oauthFlowSetup(t)
	connected := oauthFlowJSON(t, oauthFlowDo(h, "POST", "/oauth/token", "192.0.2.7", nil, oauthFlowExchange(clientID, oauthFlowCode(sv, clientID))))
	tok, _ := connected["access_token"].(string)
	code := oauthFlowCode(sv, clientID)
	codes := oauthFlowCodes(wk)
	wk.Store.Settings().NoOAuth = true
	for _, c := range []struct {
		method, target string
		form           url.Values
	}{
		{"GET", "/.well-known/oauth-protected-resource", nil},
		{"GET", "/.well-known/oauth-protected-resource/mcp", nil},
		{"GET", "/.well-known/oauth-authorization-server", nil},
		{"GET", "/oauth/authorize?" + oauthFlowAsk(clientID).Encode(), nil},
		{"POST", "/oauth/authorize", oauthFlowAnswer(clientID, "allow", "alice-pw")},
		{"POST", "/oauth/token", oauthFlowExchange(clientID, code)},
		{"POST", "/oauth/register", url.Values{"x": {"y"}}},
		{"POST", "/oauth/revoke", url.Values{"token": {tok}}},
	} {
		if w := oauthFlowDo(h, c.method, c.target, "192.0.2.7", alice, c.form); w.Code != http.StatusNotFound {
			t.Errorf("%s %s with OAuth off: %d %.200s", c.method, c.target, w.Code, w.Body)
		}
	}
	if grants, _ := wk.Access.ReadGrants(); len(grants) != 1 || oauthFlowCodes(wk) != codes {
		t.Errorf("with OAuth off: connections %+v, want the one; codes %d, want %d", grants, oauthFlowCodes(wk), codes)
	}
}

// A code used again while its first exchange still makes the connection:
// the first gets no tokens either, and the connection is ended.
func TestOAuthFlowCodeUsedAgainMeanwhile(t *testing.T) {
	t.Parallel()
	wk, sv, _, _, clientID := oauthFlowSetup(t)
	code := oauthFlowCode(sv, clientID)
	req := httptest.NewRequest("POST", "/oauth/token", strings.NewReader(oauthFlowExchange(clientID, code).Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	again := false
	tokens, err := sv.tokensForCode(wk.Store.Settings(), req, clientID, func(string) bool { // asked as the connection is written
		_, ok, copied := sv.takeCode(code)
		again = !ok && copied == ""
		return true
	})
	var refused *tokenRefusal
	if !again || !errors.As(err, &refused) || refused.code != "invalid_grant" || tokens != (access.GrantTokens{}) {
		t.Errorf("used again meanwhile %v: tokens %+v, %v", again, tokens, err)
	}
	if grants, err := wk.Access.ReadGrants(); err != nil || len(grants) != 0 {
		t.Errorf("connections left: %+v %v", grants, err)
	}
}

// Where the connections can't be read, no client is told it went well: a
// code gets no tokens, and a disconnect, which ended nothing, isn't
// answered as done.
func TestOAuthFlowConnectionsUnread(t *testing.T) {
	t.Parallel()
	wk, sv, h, _, clientID := oauthFlowSetup(t)
	if err := os.MkdirAll(wk.Store.StatePath("grants"), 0o700); err != nil { // a folder where the file belongs
		t.Fatal(err)
	}
	for route, form := range map[string]url.Values{
		"/oauth/token":  oauthFlowExchange(clientID, oauthFlowCode(sv, clientID)),
		"/oauth/revoke": {"token": {"a-token"}, "client_id": {clientID}},
	} {
		if w := oauthFlowDo(h, "POST", route, "192.0.2.9", nil, form); w.Code != http.StatusInternalServerError ||
			strings.Contains(w.Body.String(), "access_token") {
			t.Errorf("%s: %d %s", route, w.Code, w.Body)
		}
	}
}

// Whoever is no user any more as the page is made (removed since the
// checks let the request in) is offered no connection to allow and no
// password to change.
func TestPagesOfAUserGoneAreNotFound(t *testing.T) {
	t.Parallel()
	_, sv, _, _, clientID := oauthFlowSetup(t)
	for target, page := range map[string]http.HandlerFunc{
		"/oauth/authorize?" + oauthFlowAsk(clientID).Encode(): sv.oauthAuthorize,
		"/password": sv.passwordPage,
	} {
		for user, want := range map[string]int{"alice": http.StatusOK, "ghost": http.StatusNotFound, "": http.StatusNotFound} {
			req := httptest.NewRequest("GET", target, nil)
			req.Host = oauthFlowHost
			w := httptest.NewRecorder()
			page(w, withAsker(req, access.AsUser(user), ""))
			if w.Code != want {
				t.Errorf("%.16s as %q: %d, want %d", target, user, w.Code, want)
			}
		}
	}
}
