package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"zonewiki/internal/people"
)

// While .zone/links can't be read, the page of a link that works and of one
// made up say the same: that it can't be told now, not that the link doesn't
// work. No try is counted, whatever the number, and once the file is mended
// the link opens. The Users tab says that the open links can't be read.
func TestLinksThatCantBeReadAreNotNoLinks(t *testing.T) {
	t.Parallel()
	wk := raceWiki(t)
	sv := web(wk)
	h := sv.NewHandler()
	invite, err := wk.Spaces.MakeLink(wk.Store.Settings(), "invite", "eve", people.RoleEditor, "bob")
	if err != nil {
		t.Fatal(err)
	}
	reset, err := wk.Spaces.MakeLink(wk.Store.Settings(), "reset", "alice", "", "bob")
	if err != nil {
		t.Fatal(err)
	}
	send := func(method, token string) *httptest.ResponseRecorder {
		form := url.Values{"password": {"eve-pw-12"}, "again": {"eve-pw-12"}}.Encode()
		r := httptest.NewRequest(method, "/welcome/"+token, strings.NewReader(form))
		r.Host = "localhost:5000"
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	users := func() string {
		w := httptest.NewRecorder()
		sv.showUsers(w, withUser(httptest.NewRequest("GET", "/admin/users", nil), "bob"), http.StatusOK, "", "")
		return w.Body.String()
	}
	const unread = "The open links can't be read just now"
	if page := users(); strings.Contains(page, unread) || !strings.Contains(page, "/admin/users/eve/revoke") {
		t.Error("the Users tab doesn't list the open links")
	}
	path := wk.Store.StatePath("links")
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[{"), 0o600); err != nil {
		t.Fatal(err)
	}
	said := ""
	for range 8 { // more than the wrong tries that are free
		for _, method := range []string{"GET", "POST"} {
			for _, token := range []string{invite, reset, strings.Repeat("0", 64)} {
				w := send(method, token)
				body := strings.ReplaceAll(w.Body.String(), token, "TOKEN")
				if w.Code != http.StatusServiceUnavailable || !strings.Contains(body, "can't be read just now") || strings.Contains(body, "doesn't work") {
					t.Fatalf("%s: %d %s", method, w.Code, body)
				}
				if _, said1, _ := strings.Cut(body, `<div class="login-wrap">`); said == "" {
					said = said1
				} else if said != said1 {
					t.Fatalf("one link's page says %s, another's %s", said, said1)
				}
			}
		}
	}
	if page := users(); !strings.Contains(page, unread) || strings.Contains(page, "/revoke") {
		t.Error("the Users tab doesn't say that the open links can't be read")
	}
	if err := os.WriteFile(path, good, 0o600); err != nil {
		t.Fatal(err)
	}
	if w := send("GET", invite); w.Code != http.StatusOK {
		t.Errorf("mended: %d", w.Code)
	}
	if w := send("GET", strings.Repeat("0", 64)); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "This link doesn't work") {
		t.Errorf("made up, mended: %d", w.Code)
	}
}
