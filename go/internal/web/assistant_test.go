package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// Connect an assistant is a user's page: a wiki without users (behind
// the setup gate, but asked directly) shows none of it and makes no
// token, and no token is written for who is no user.
func TestTheAssistantPageIsOnlyAUsers(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "password = "+people.HashPassword("wiki-pw-1")+"\n")
	sv := web(wk)
	w := httptest.NewRecorder()
	sv.assistantPage(w, httptest.NewRequest("GET", "/assistant", nil))
	if w.Code != http.StatusNotFound {
		t.Errorf("GET /assistant without users: %d", w.Code)
	}
	req := httptest.NewRequest("POST", "/assistant/token", strings.NewReader("password=wiki-pw-1"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	sv.assistantTokenRoute(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("POST /assistant/token without users: %d", w.Code)
	}
	users := web(raceWiki(t))
	r := withAsker(httptest.NewRequest("POST", "/assistant/token", nil), access.AsUser("bob"), "")
	for _, name := range []string{"", "carol"} {
		// Refused before the write, in its own words, not by the reload after.
		if err := users.setToken(r, name, "", people.HashToken("t"), false); err == nil || !strings.Contains(err.Error(), "no user of this wiki") {
			t.Errorf("a token written for %q: %v", name, err)
		}
	}
}

// A list of connections that can't be read is said as such on the page,
// not as "No assistant is connected": they may still work.
func TestTheAssistantPageSaysUnreadableConnections(t *testing.T) {
	wk := raceWiki(t)
	if err := os.MkdirAll(wk.Store.StatePath("grants"), 0o700); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	web(wk).assistantPage(w, withAsker(httptest.NewRequest("GET", "/assistant", nil), access.AsUser("alice"), ""))
	if body := w.Body.String(); w.Code != http.StatusOK || strings.Contains(body, "No assistant is connected") ||
		!strings.Contains(body, "can't be read") {
		t.Errorf("GET /assistant: %d %s", w.Code, body)
	}
}

// A token's form refused, making one or revoking it, comes back in its own
// token's row alone, open, why once, in it; what was typed as the password
// isn't in the page, no cache keeps it, and the token there works on. An
// account several sign in to has no such row: why stands at the top.
func TestARefusedTokenFormComesBackInItsRow(t *testing.T) {
	alice := "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\n" +
		people.TokenKey(false) + " = " + people.HashToken("t") + "\n" + people.TokenKey(true) + " = " + people.HashToken("tr") + "\n"
	refused := func(wk *wiki.Wiki, route func(*Server) http.HandlerFunc, kind string) string {
		t.Helper()
		r := httptest.NewRequest("POST", "/assistant/x", strings.NewReader("password=typed-wrong&kind="+kind))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		route(web(wk))(w, withUser(r, "alice"))
		page := w.Body.String()
		if w.Code < 400 || strings.Count(page, `role="alert"`) != 1 || strings.Contains(page, "typed-wrong") || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("refused, kind %q: %d, said %d times, %s", kind, w.Code, strings.Count(page, `role="alert"`), w.Header().Get("Cache-Control"))
		}
		return page
	}
	making := func(sv *Server) http.HandlerFunc { return sv.assistantTokenRoute }
	revoking := func(sv *Server) http.HandlerFunc { return sv.assistantRevokeRoute }
	for _, c := range []struct {
		name  string
		route func(*Server) http.HandlerFunc
		why   string
	}{{"making", making, "Incorrect password"}, {"revoking", revoking, "no token was changed"}} {
		for row, kind := range []string{"", "read"} {
			wk, path := wikitest.ConfigWiki(t, alice)
			if c.name == "revoking" { // the file has her no more, which the settings in effect don't know yet
				if err := os.WriteFile(path, []byte("[user bob]\npassword = "+people.HashPassword("b")+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			rows := strings.Split(refused(wk, c.route, kind), `<details class="group-manage space-manage"`)
			if len(rows) != 3 {
				t.Fatalf("%s: %d rows of a token", c.name, len(rows)-1)
			}
			for i, r := range rows[1:] {
				r, _, _ = strings.Cut(r, "</details>")
				if in := i == row; strings.HasPrefix(r, " open>") != in || strings.Contains(r, `role="alert">`) != in || strings.Contains(r, c.why) != in {
					t.Errorf("%s, kind %q, row %d: %s", c.name, kind, i, r)
				}
			}
			if u := wk.Store.Settings().Users["alice"]; u.MCPToken == "" || u.MCPReadToken == "" {
				t.Errorf("%s refused took a token away", c.name)
			}
		}
	}
	shared, _ := wikitest.ConfigWiki(t, alice+"shared = yes\n")
	for _, route := range []func(*Server) http.HandlerFunc{making, revoking} {
		if page := refused(shared, route, "read"); strings.Contains(page, `<details class="group-manage`) {
			t.Error("a shared account's page has a token's form")
		}
	}
}
