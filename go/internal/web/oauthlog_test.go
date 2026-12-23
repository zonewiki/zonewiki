package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/wiki/wikitest"
)

// logged: the OAuth log's lines for the requests made while it runs,
// without their time.
func logged(t *testing.T) *[]string {
	t.Helper()
	var lines []string
	wikitest.Set(t, &oauthLogWrite, func(line string) {
		at, rest, _ := strings.Cut(line, " ")
		if !regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$`).MatchString(at) {
			t.Errorf("no time in front: %s", line)
		}
		lines = append(lines, rest)
	})
	return &lines
}

// Each request of a connect is a line: what was asked, by which client,
// the status, and why it was refused.
func TestOAuthLogSaysWhoAskedAndWhyNot(t *testing.T) {
	wk, _, h, alice, client := oauthFlowSetup(t)
	wk.Store.Settings().OAuthLog = true
	lines := logged(t)
	ask := func(key, value string) url.Values {
		q := oauthFlowAsk(client)
		q.Set(key, value)
		return q
	}
	const page = "/oauth/authorize"
	allow := ask("answer", "allow")
	allow.Set("password", "alice-pw")
	for _, c := range []struct {
		method, target string
		session        bool
		form           url.Values
		want           string
	}{
		{"POST", "/mcp", false, nil, `POST /mcp 401 client="" agent="" refused="Unauthorized: wrong or missing bearer token"`},
		{"GET", "/.well-known/oauth-authorization-server", false, nil, `GET /.well-known/oauth-authorization-server 200 client="" agent=""`},
		{"GET", "/.well-known/openid-configuration", false, nil, `GET /.well-known/openid-configuration 404 client="" agent="" refused="404 page not found"`},
		{"GET", page + "?" + ask("", "").Encode(), false, nil, `GET /oauth/authorize 302 client="C" agent=""`},
		{"GET", "/login?next=" + url.QueryEscape(page+"?"+ask("", "").Encode()), false, nil, `GET /login 200 client="C" agent=""`},
		{"GET", page + "?" + ask("", "").Encode(), true, nil, `GET /oauth/authorize 200 client="C" agent=""`},
		{"GET", page + "?" + ask("client_id", "zc1.x").Encode(), true, nil,
			`GET /oauth/authorize 400 client="" agent="" refused="This request names no client this wiki knows. Start again from your assistant: add this wiki there once more."`},
		{"GET", page + "?" + ask("redirect_uri", "https://other.example/cb").Encode(), true, nil,
			`GET /oauth/authorize 400 client="C" agent="" refused="This request asks for its answer at an address its client didn't register. Nothing was allowed."`},
		{"POST", page, true, ask("answer", "deny"), `POST /oauth/authorize 200 client="C" agent="" refused="The user answered Deny."`},
		{"POST", page, true, allow, `POST /oauth/authorize 200 client="C" agent=""`},
		{"POST", page, true, ask("answer", "allow"), `POST /oauth/authorize 403 client="C" agent="" refused="Incorrect password: nothing was allowed."`},
		{"POST", "/oauth/token", false, oauthFlowExchange(client, "not-a-code"),
			`POST /oauth/token 400 client="C" agent="" refused="invalid_grant: The code is wrong, used or older than a minute."`},
		{"POST", "/oauth/revoke", false, url.Values{"token": {"x"}, "client_id": {client}}, `POST /oauth/revoke 200 client="C" agent=""`},
	} {
		*lines = nil
		cookie := alice
		if !c.session {
			cookie = nil
		}
		oauthFlowDo(h, c.method, c.target, "192.0.2.77", cookie, c.form)
		if !slices.Equal(*lines, []string{c.want}) {
			t.Errorf("%s %.40s:\n got %q\nwant %q", c.method, c.target, *lines, c.want)
		}
	}
}

// A registration's line names the client; a JSON-RPC refusal at /mcp says
// why, but not what the client's version header held.
func TestOAuthLogOfJSONBodies(t *testing.T) {
	wk, sv, h, _, client := oauthFlowSetup(t)
	tokens := oauthFlowJSON(t, oauthFlowDo(h, "POST", "/oauth/token", "192.0.2.78", nil, oauthFlowExchange(client, oauthFlowCode(sv, client))))
	access, _ := tokens["access_token"].(string)
	wk.Store.Settings().OAuthLog = true
	lines := logged(t)
	for _, c := range []struct{ target, body, want string }{
		{"/oauth/register", `{"client_name":"Claude","redirect_uris":["https://client.example/cb"]}`, `POST /oauth/register 201 client="Claude" agent=""`},
		{"/mcp", `{bad`, `POST /mcp 400 client="" agent="" refused="-32700: Parse error"`},
		{"/mcp", "[" + strings.Repeat("1,", mcpBatchMost) + "1]",
			`POST /mcp 400 client="" agent="" refused="-32600: Invalid Request: a batch holds at most 20 messages"`},
		{"/mcp", `{"jsonrpc":"2.0","id":"s3cret","method":"server/discover"}`, `POST /mcp 400 client="" agent="" refused="-32000"`},
	} {
		*lines = nil
		r := httptest.NewRequest("POST", c.target, strings.NewReader(c.body))
		r.Host = oauthFlowHost
		r.Header.Set("Authorization", "Bearer "+access)
		r.Header.Set("MCP-Protocol-Version", "s3cret")
		h.ServeHTTP(httptest.NewRecorder(), r)
		if !slices.Equal(*lines, []string{c.want}) {
			t.Errorf("%s %.40s:\n got %q\nwant %q", c.target, c.body, *lines, c.want)
		}
	}
}

// Whatever part of a request or its answer holds a secret, the line
// doesn't, and the route still gets the whole body.
func TestOAuthLogNamesNoSecret(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "oauth-log = yes\n")
	lines := logged(t)
	const secret = "s3cret"
	fields := url.Values{}
	for _, name := range []string{"code", "code_verifier", "client_secret", "client_id", "access_token", "refresh_token", "token",
		"state", "password", "redirect_uri", "error", "scope"} {
		fields.Set(name, "https://chatgpt.com/cb?code="+secret)
	}
	form, asJSON := fields.Encode(), `{"code":"`+secret+`","client_name":"`+secret+`","error":"`+secret+`"}`
	for _, target := range []string{"/oauth/token", "/oauth/authorize", "/oauth/register", "/mcp", "/mcp/" + secret, "/oauth/" + secret,
		"/oauth/token&code=" + secret, "/.well-known/oauth-protected-resource/mcp/" + secret, "/login?next=%2Foauth%2Fauthorize"} {
		for _, status := range []int{200, 302, 400} {
			for body, kind := range map[string]string{form: "application/x-www-form-urlencoded", asJSON: "application/json"} {
				h := web(wk).oauthLog(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if status == 400 {
						_ = r.ParseForm()
					}
					if b, _ := io.ReadAll(r.Body); status != 400 && string(b) != body {
						t.Errorf("%s: the route got %q", target, b)
					}
					w.Header().Set("Location", "https://chatgpt.com/cb?code="+secret+"#"+secret)
					w.Header().Set("Refresh", "0; url=https://chatgpt.com/cb?code="+secret)
					w.Header().Set("Set-Cookie", "zone_session="+secret)
					if status == 400 {
						oauthError(w, status, "invalid_grant", "Wrong.")
						return
					}
					writeJSON(w, status, map[string]string{"access_token": secret, "error": secret})
				}))
				sep := "?"
				if strings.Contains(target, "?") {
					sep = "&"
				}
				r := httptest.NewRequest("POST", target+sep+form, strings.NewReader(body))
				for _, name := range []string{"Authorization", "Cookie", "Referer", "Origin", "Mcp-Session-Id", "X-Else"} {
					r.Header.Set(name, "k="+secret)
				}
				r.Header.Set("Content-Type", kind)
				h.ServeHTTP(httptest.NewRecorder(), r)
			}
		}
	}
	if len(*lines) != 9*3*2 {
		t.Errorf("%d lines", len(*lines))
	}
	for _, line := range *lines {
		if strings.Contains(line, secret) || strings.Contains(line, "chatgpt.com") {
			t.Errorf("the log names a secret: %s", line)
		}
	}
}

// What a client chose (its name, its User-Agent, the path, a refusal that
// quotes it) makes neither a second line nor another part of its own.
func TestOAuthLogLineCannotBeForged(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "oauth-log = yes\n")
	lines := logged(t)
	const forged = "x\" refused=\"y\r\nZonewiki: oauth-log \u2028\x1b[2J"
	const quoted = `"x\" refused=\"y\r\nZonewiki: oauth-log \u2028\x1b[2J"`
	h := web(wk).oauthLog(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		oauthLogNote(w, forged, "")
		http.Error(w, forged, http.StatusBadRequest)
	}))
	r := httptest.NewRequest("GET", "/mcp/a%0AZonewiki:%20oauth-log", nil)
	r.Header.Set("User-Agent", forged)
	h.ServeHTTP(httptest.NewRecorder(), r)
	want := "GET /mcp/… 400 client=" + quoted + " agent=" + quoted + " refused=" + quoted
	if !slices.Equal(*lines, []string{want}) {
		t.Errorf("got  %q\nwant %q", *lines, want)
	}
	// Nor a line without end.
	*lines = nil
	r = httptest.NewRequest("GET", "/mcp"+strings.Repeat("/mcp", 5000), nil)
	r.Header.Set("User-Agent", strings.Repeat("u", 5000))
	h.ServeHTTP(httptest.NewRecorder(), r)
	if len(*lines) != 1 || len((*lines)[0]) > 1000 {
		t.Errorf("a line of %d bytes", len(strings.Join(*lines, "\n")))
	}
}

// Off by default, and only for a connect's routes.
func TestOAuthLogIsOffAndNarrow(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "")
	lines := logged(t)
	h := web(wk).oauthLog(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/oauth/token", strings.NewReader("code=x")))
	if len(*lines) != 0 {
		t.Errorf("off, but %v", *lines)
	}
	wk.Store.Settings().OAuthLog = true
	for path, want := range map[string]bool{
		"/mcp": true, "/oauth/register": true, "/.well-known/oauth-authorization-server/mcp": true, "/token": true,
		"/login?next=%2Foauth%2Fauthorize%3Fx%3D1": true, "/login": false, "/login?next=%2Fpage%2Fx": false,
		"/page/main/index": false, "/api/tasks": false, "/assistant": false,
	} {
		*lines = nil
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil))
		if got := len(*lines) == 1; got != want {
			t.Errorf("%s: logged %v", path, got)
		}
	}
}
