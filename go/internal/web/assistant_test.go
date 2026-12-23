package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/people"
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
