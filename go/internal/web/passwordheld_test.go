package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/wiki/wikitest"
)

// A form that asks for the password again changes nothing where, while its
// body was held open, the password was set anew (by its user or a reset
// link) or the user disabled or made shared: the password it was checked
// against opens nothing any more. A new password meanwhile is answered as a
// wrong one is, and no session comes with it. Left alone, each form makes
// its change.
func TestAHeldFormOfAnOldPasswordChangesNothing(t *testing.T) {
	const old, set = "alice-pw-1", "set-meanwhile-1"
	oldHash, setHash := people.HashPassword(old), people.HashPassword(set)
	forms := map[string]struct {
		form  url.Values
		done  int
		wrong string
	}{
		"/password":        {url.Values{"current": {old}, "password": {"held-pw-1"}, "again": {"held-pw-1"}}, http.StatusSeeOther, "Incorrect password: nothing was changed."},
		"/email":           {url.Values{"password": {old}, "email": {"held@example.org"}}, http.StatusSeeOther, "Incorrect password: nothing was changed."},
		"/assistant/token": {url.Values{"password": {old}}, http.StatusOK, "Incorrect password: no token was made."},
	}
	for name, c := range map[string]struct {
		change func(f *settingsfile.File) // nil: none
		status int                        // 0: as the form is answered when it is done
	}{
		"left alone":     {nil, 0},
		"a new password": {func(f *settingsfile.File) { f.Set("alice", "password", setHash) }, http.StatusForbidden},
		"disabled":       {func(f *settingsfile.File) { f.Set("alice", "disabled", "yes") }, http.StatusForbidden},
		"made shared":    {func(f *settingsfile.File) { f.Set("alice", "shared", "yes") }, http.StatusConflict},
	} {
		for route, form := range forms {
			t.Run(name+" "+route, func(t *testing.T) {
				wk, path := wikitest.ConfigWiki(t, "[user alice]\npassword = "+oldHash+"\n[user dana]\npassword = "+oldHash+"\nrole = admin\n")
				wikitest.Set(t, &wk.Store.Cfg.Mail.Spool, true)
				cookie, held := gateSession(t, wk, "alice"), ""
				text := func() string {
					b, err := os.ReadFile(path)
					if err != nil {
						t.Fatal(err)
					}
					return string(b)
				}
				body := form.form.Encode()
				r := httptest.NewRequest("POST", route, nil)
				r.Body = &swapBody{r: strings.NewReader(body), swap: func() {
					if c.change != nil {
						if err := wk.Spaces.ChangeSettings("dana", func(f *settingsfile.File) error { c.change(f); return nil }); err != nil {
							t.Error(err)
						}
					}
					held = text()
				}}
				r.ContentLength, r.Host = int64(len(body)), "localhost"
				r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				r.AddCookie(cookie)
				w := httptest.NewRecorder()
				web(wk).NewHandler().ServeHTTP(w, r)
				if held == "" {
					t.Fatal("the body wasn't read")
				}
				if c.status == 0 {
					if w.Code != form.done || text() == held {
						t.Errorf("not done: %d", w.Code)
					}
					return
				}
				if w.Code != c.status || text() != held {
					t.Errorf("%d, want %d; the file changed: %v", w.Code, c.status, text() != held)
				}
				if c.status == http.StatusForbidden && !strings.Contains(w.Body.String(), form.wrong) {
					t.Errorf("not answered as a wrong password: %s", w.Body)
				}
				if route == "/password" && setupCookie(w) != nil {
					t.Error("a session comes with the refusal")
				}
			})
		}
	}
}
