package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// emailGate holds a user without a confirmed address to emailExempt's
// routes, where the wiki requires one: a page's GET goes to Notifications,
// anything else gets 403 with the sentence; a user with an address, an MCP
// token's request and a request without a user go through. Without mail
// in the deployment no one could confirm an address, so no one is held.
func TestRequireEmailGate(t *testing.T) {
	t.Parallel()
	hash := people.HashPassword("p")
	wk, _ := wikitest.ConfigWiki(t, "require-email = yes\n[user alice]\npassword = "+hash+
		"\n[user bob]\npassword = "+hash+"\nemail = bob@example.org\n")
	wikitest.Set(t, &wk.Store.Cfg.Mail.Spool, true)
	mux := http.NewServeMux()
	ok := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) }
	for pattern := range emailExempt {
		mux.HandleFunc(pattern, ok)
	}
	for _, pattern := range []string{"GET /page/{slug...}", "POST /api/save/{slug...}", "GET /api/tasks", "GET /assistant"} {
		mux.HandleFunc(pattern, ok)
	}
	h := web(wk).emailGate(mux, mux)
	do := func(r *http.Request) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	as := func(method, target, user string) *http.Request {
		return withUser(httptest.NewRequest(method, target, nil), user)
	}
	for _, c := range []struct{ method, target string }{
		{"GET", "/notifications"}, {"POST", "/notifications"}, {"POST", "/email"}, {"POST", "/email/resend"},
		{"GET", "/email/confirm/x"}, {"POST", "/email/confirm/x"}, {"POST", "/logout"},
		{"GET", "/oauth/authorize"}, {"POST", "/oauth/authorize"}, {"GET", "/password"}, {"POST", "/password"},
	} {
		if w := do(as(c.method, c.target, "alice")); w.Code != http.StatusTeapot {
			t.Errorf("%s %s held: %d", c.method, c.target, w.Code)
		}
	}
	for _, target := range []string{"/page/main/index", "/assistant"} {
		if w := do(as("HEAD", target, "alice")); w.Code != http.StatusFound {
			t.Errorf("HEAD %s: %d", target, w.Code)
		}
		if w := do(as("GET", target, "alice")); w.Code != http.StatusFound || w.Header().Get("Location") != notificationsHref {
			t.Errorf("GET %s: %d %q", target, w.Code, w.Header().Get("Location"))
		}
	}
	for _, c := range []struct{ method, target string }{{"POST", "/api/save/index"}, {"GET", "/api/tasks"}} {
		w := do(as(c.method, c.target, "alice"))
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), wiki.MsgEmailRequired.With().String()) {
			t.Errorf("%s %s: %d %s", c.method, c.target, w.Code, w.Body)
		}
	}
	if w := do(as("POST", "/api/save/index", "bob")); w.Code != http.StatusTeapot {
		t.Errorf("bob has an address: %d", w.Code)
	}
	token := as("GET", "/api/tasks", "alice")
	token = token.WithContext(context.WithValue(token.Context(), byTokenKey{}, true))
	if w := do(token); w.Code != http.StatusTeapot {
		t.Errorf("an MCP token's request: %d", w.Code)
	}
	if w := do(httptest.NewRequest("GET", "/page/main/index", nil)); w.Code != http.StatusTeapot {
		t.Errorf("no user: %d", w.Code)
	}
	wk.Store.Cfg.Mail.Spool = false
	if w := do(as("POST", "/api/save/index", "alice")); w.Code != http.StatusTeapot {
		t.Errorf("held without mail: %d", w.Code)
	}
}
