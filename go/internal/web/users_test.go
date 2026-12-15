package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// A login checks one password, whoever it names: an unknown name, a
// wrong or right password, a disabled or a waiting user's (whose login
// said so with a second check, which told by its time which names are
// disabled).
func TestOneCheckATry(t *testing.T) {
	wk := wikitest.New(t, nil)
	hash := people.HashPassword("pw")
	s := wk.Store.Settings()
	s.Users = map[string]*wiki.User{"alice": {Name: "alice", PasswordHash: hash},
		"dora": {Name: "dora", PasswordHash: hash, Disabled: true},
		"pat":  {Name: "pat", PasswordHash: hash, Disabled: true, Pending: true}}
	for _, c := range []struct{ name, password, says string }{
		{"nobody", "pw", "Incorrect user name"}, {"alice", "nope", "Incorrect user name"}, {"alice", "pw", ""},
		{"dora", "nope", "Incorrect user name"}, {"dora", "pw", "is disabled"}, {"pat", "nope", "Incorrect user name"},
		{"pat", "pw", "waits for an admin"},
	} {
		form := url.Values{"username": {c.name}, "password": {c.password}}
		r := httptest.NewRequest("POST", "/login", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.RemoteAddr = "203.0.113." + store.Itoa(len(c.name)+len(c.password)) + ":1"
		w := httptest.NewRecorder()
		before := people.KeysDerived.Load()
		web(wk).login(w, r)
		if n := people.KeysDerived.Load() - before; n != 1 {
			t.Errorf("%s/%s: %d checks", c.name, c.password, n)
		}
		if c.says == "" && w.Code != http.StatusFound || c.says != "" && !strings.Contains(w.Body.String(), c.says) {
			t.Errorf("%s/%s: %d %q", c.name, c.password, w.Code, w.Body.String())
		}
	}
}
