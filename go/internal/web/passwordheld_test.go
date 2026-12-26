package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"zonewiki/internal/access"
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
	t.Parallel()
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
		"pending":        {func(f *settingsfile.File) { f.Set("alice", "pending", "yes") }, http.StatusForbidden},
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
				body := pageUserField + "=alice&" + form.form.Encode() // as the browser sends it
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

// A connection is given more only while the password its form was checked
// with is still its user's and they aren't disabled, though the form's body
// was held open across the change; less is taken from it all the same.
func TestAHeldFormOfAnOldPasswordWidensNoConnection(t *testing.T) {
	t.Parallel()
	const old = "alice-pw-1"
	oldHash, setHash := people.HashPassword(old), people.HashPassword("set-meanwhile-1")
	wider := url.Values{"may": {"write"}, "see-spaces": {"all"}, "see": {"private"}, "password": {old}}
	for name, c := range map[string]struct {
		had    access.Less
		form   url.Values
		change func(f *settingsfile.File) // nil: none
		status int
		reads  bool // the connection only reads after it
	}{
		"left alone":           {access.Less{ReadOnly: true}, wider, nil, http.StatusSeeOther, false},
		"a new password":       {access.Less{ReadOnly: true}, wider, func(f *settingsfile.File) { f.Set("alice", "password", setHash) }, http.StatusForbidden, true},
		"disabled":             {access.Less{ReadOnly: true}, wider, func(f *settingsfile.File) { f.Set("alice", "disabled", "yes") }, http.StatusForbidden, true},
		"less, a new password": {access.Less{}, url.Values{"may": {"read"}, "see-spaces": {"all"}, "see": {"private"}}, func(f *settingsfile.File) { f.Set("alice", "password", setHash) }, http.StatusSeeOther, true},
	} {
		wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+oldHash+"\n[user bob]\npassword = "+oldHash+"\nrole = admin\n")
		_, id, err := wk.Access.NewGrant("alice", "C", people.HashToken("c"), "client.example", c.had, func(string) bool { return true })
		if err != nil {
			t.Fatal(err)
		}
		body, held := pageUserField+"=alice&"+c.form.Encode(), false
		r := httptest.NewRequest("POST", "/assistant/connections/"+id+"/change", nil)
		r.Body = &swapBody{r: strings.NewReader(body), swap: func() {
			if held = true; c.change != nil {
				change(t, wk, c.change)()
			}
		}}
		r.ContentLength, r.Host = int64(len(body)), "localhost"
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(gateSession(t, wk, "alice"))
		w := httptest.NewRecorder()
		web(wk).NewHandler().ServeHTTP(w, r)
		if !held {
			t.Fatalf("%s: the body wasn't read", name)
		}
		if g, _ := wk.Access.UserGrant("alice", id); w.Code != c.status || g.Less.ReadOnly != c.reads {
			t.Errorf("%s: %d, want %d; it only reads: %v", name, w.Code, c.status, g.Less.ReadOnly)
		}
		if c.status == http.StatusForbidden && !strings.Contains(w.Body.String(), "Incorrect password: nothing was changed.") {
			t.Errorf("%s: not answered as a wrong password: %s", name, w.Body)
		}
	}
}

// A mail address is confirmed only by who isn't disabled and has the
// password still that their request was let in with; an account several
// people sign in to confirms its own as ever.
func TestAnAddressIsConfirmedUnderThePasswordLetInWith(t *testing.T) {
	t.Parallel()
	const email = "alice@example.org"
	oldHash, setHash := people.HashPassword("alice-pw-1"), people.HashPassword("set-meanwhile-1")
	for name, c := range map[string]struct {
		change func(f *settingsfile.File) // nil: none
		status int
	}{
		"left alone":     {nil, http.StatusSeeOther},
		"shared":         {func(f *settingsfile.File) { f.Set("alice", "shared", "yes") }, http.StatusSeeOther},
		"a new password": {func(f *settingsfile.File) { f.Set("alice", "password", setHash) }, http.StatusForbidden},
		"disabled":       {func(f *settingsfile.File) { f.Set("alice", "disabled", "yes") }, http.StatusForbidden},
	} {
		wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+oldHash+"\nemail-pending = "+email+"\n[user bob]\npassword = "+oldHash+"\nrole = admin\n")
		wikitest.Set(t, &wk.Store.Cfg.Mail.Spool, true)
		sv, alice := web(wk), access.AsUser("alice")
		alice.Since = wk.Store.Settings()
		if c.change != nil {
			change(t, wk, c.change)()
		}
		r := httptest.NewRequest("POST", "/email/confirm/x", nil)
		r.SetPathValue("token", sv.confirmToken("alice", email, wk.Store.Now().Add(confirmLifetime)))
		w := httptest.NewRecorder()
		sv.emailConfirmRoute(w, withAsker(r, alice, ""))
		done := c.status == http.StatusSeeOther
		if u := wk.Store.Settings().Users["alice"]; w.Code != c.status || (u.Email == email) != done || (u.EmailPending == "") != done {
			t.Errorf("%s: %d, want %d; address %q, to confirm %q", name, w.Code, c.status, u.Email, u.EmailPending)
		}
	}
}
