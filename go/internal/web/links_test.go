package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki/wikitest"
)

// The address of an invite or sign-up link: on the base-url setting when
// there is one; else the admin's link on the address their request came in
// on (https when a proxy says so), and a sign-up mail's the path alone.
func TestLinkAddresses(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n") // who makes links
	shown := regexp.MustCompile(`<code class="users-link">([^<]*)</code>`)
	for i, c := range []struct {
		base, proto, want string
	}{
		{"", "", "http://wiki.local/welcome/"},
		{"", "https", "https://wiki.local/welcome/"},
		{"https://wiki.example.org", "", "https://wiki.example.org/welcome/"},
	} {
		wk.Store.Settings().BaseURL = c.base
		form := url.Values{"name": {"dave" + store.Itoa(i)}, "role": {"editor"}}
		r := httptest.NewRequest("POST", "http://wiki.local/admin/users/invite", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if c.proto != "" {
			r.Header.Set("X-Forwarded-Proto", c.proto)
		}
		w := httptest.NewRecorder()
		web(wk).inviteRoute(w, withUser(r, "alice"))
		m := shown.FindStringSubmatch(w.Body.String())
		if w.Code != 200 || m == nil || !regexp.MustCompile(`^`+regexp.QuoteMeta(c.want)+`[0-9a-f]{64}$`).MatchString(m[1]) {
			t.Errorf("base %q, proto %q: %d %q, want %s<token>", c.base, c.proto, w.Code, m, c.want)
		}
	}
	wk.Store.Cfg.Mail = store.MailConfig{Spool: true}
	outbox := filepath.Join(wk.Store.Cfg.Data, ".zone", "outbox")
	for i, c := range []struct{ base, want string }{
		{"", "\n\n/welcome/"},
		{"https://wiki.example.org", "\n\nhttps://wiki.example.org/welcome/"},
	} {
		wk.Store.Settings().BaseURL = c.base
		_ = os.RemoveAll(outbox)
		if err := wk.Spaces.MailSignup(wk.Store.Settings(), "eve"+store.Itoa(i)+"@example.org"); err != nil {
			t.Fatal(err)
		}
		files, _ := os.ReadDir(outbox)
		if len(files) != 1 {
			t.Fatalf("base %q: %d mails", c.base, len(files))
		}
		b, _ := os.ReadFile(filepath.Join(outbox, files[0].Name()))
		var mail store.SpooledMail
		if err := json.Unmarshal(b, &mail); err != nil {
			t.Fatal(err)
		}
		if !regexp.MustCompile(regexp.QuoteMeta(c.want) + `[0-9a-f]{64}\n\n`).MatchString(mail.Body) {
			t.Errorf("base %q: mail %q, want %s<token>", c.base, mail.Body, c.want)
		}
	}
}

// An invite made by an admin who is lowered while the link is used: the
// link is ended (EndFormerAdminsLinks), and the invite makes no user:
// it is judged at its write (UseLink).
func TestAnInviteOfALoweredAdminMakesNoUser(t *testing.T) {
	wk := raceWiki(t)
	sv := web(wk)
	token, err := wk.Spaces.MakeLink(wk.Store.Settings(), "invite", "eve", people.RoleAdmin, "bob")
	if err != nil {
		t.Skipf("no link: %v", err)
	}
	form := url.Values{"password": {"eve-pw-12"}, "again": {"eve-pw-12"}}.Encode()
	req := httptest.NewRequest("POST", "/welcome/"+token, nil)
	req.Body = &swapBody{r: strings.NewReader(form), swap: func() {
		change(t, wk, func(f *settingsfile.File) {
			f.Set("alice", "role", people.RoleAdmin)
			f.Unset("bob", "role")
		})()
	}}
	req.ContentLength = int64(len(form))
	req.Host = "localhost:5000"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	sv.NewHandler().ServeHTTP(w, req)
	if wk.Store.Settings().IsAdmin("bob") {
		t.Fatal("bob wasn't lowered")
	}
	if u := wk.Store.Settings().Users["eve"]; u != nil {
		t.Errorf("an invite of a lowered admin made %s (admin %v)", u.Name, wk.Store.Settings().IsAdmin("eve"))
	}
}

// An invite revoked while its form is on the way (a body held open as
// long as one likes) makes no user: it is judged at its write (UseLink).
func TestARevokedInviteMakesNoUser(t *testing.T) {
	wk := raceWiki(t)
	sv := web(wk)
	token, err := wk.Spaces.MakeLink(wk.Store.Settings(), "invite", "eve", people.RoleAdmin, "bob")
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{"password": {"eve-pw-12"}, "again": {"eve-pw-12"}}.Encode()
	req := httptest.NewRequest("POST", "/welcome/"+token, nil)
	req.Body = &swapBody{r: strings.NewReader(form), swap: func() {
		if found, err := wk.Spaces.RevokeLink("eve"); !found || err != nil {
			t.Errorf("revoke: %v %v", found, err)
		}
	}}
	req.ContentLength = int64(len(form))
	req.Host = "localhost:5000"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	sv.NewHandler().ServeHTTP(httptest.NewRecorder(), req)
	if wk.Store.Settings().Users["eve"] != nil {
		t.Error("a revoked invite made its user")
	}
}

// A sign-up whose form comes after sign-up was turned off makes no user:
// it is judged at its write (UseSignup).
func TestASignupAfterSignupWentOffMakesNoUser(t *testing.T) {
	wk := raceWiki(t)
	change(t, wk, func(f *settingsfile.File) { f.Set("", "base-url", "https://wiki.example.org") })()
	wk.Store.Cfg.Signup, wk.Store.Cfg.Mail = true, store.MailConfig{Spool: true}
	if err := wk.Spaces.MailSignup(wk.Store.Settings(), "eve@example.org"); err != nil {
		t.Fatal(err)
	}
	outbox := filepath.Join(wk.Store.Cfg.Data, ".zone", "outbox")
	files, _ := os.ReadDir(outbox)
	if len(files) != 1 {
		t.Fatalf("%d mails", len(files))
	}
	b, _ := os.ReadFile(filepath.Join(outbox, files[0].Name()))
	token := regexp.MustCompile(`/welcome/([0-9a-f]{64})`).FindStringSubmatch(string(b))
	if token == nil {
		t.Fatalf("no link in %s", b)
	}
	form := url.Values{"username": {"eve"}, "password": {"eve-pw-12"}, "again": {"eve-pw-12"}}.Encode()
	req := httptest.NewRequest("POST", "/welcome/"+token[1], nil)
	req.Body = &swapBody{r: strings.NewReader(form), swap: change(t, wk, func(f *settingsfile.File) { f.Unset("", "base-url") })}
	req.ContentLength = int64(len(form))
	req.Host = "localhost:5000"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	web(wk).NewHandler().ServeHTTP(httptest.NewRecorder(), req)
	if wk.Store.Settings().Users["eve"] != nil {
		t.Error("a sign-up after sign-up went off made its user")
	}
}

// An invite refused brings the Users tab back with Invite user's form open,
// why once, in it, and the name and role as they were sent; a role that is
// none is never sent back as admin, a browser's first choice. Another
// change's refusal leaves the form closed.
func TestARefusedInviteComesBackInItsForm(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	sv := web(wk)
	post := func(path string, h http.HandlerFunc, form url.Values) string {
		r := httptest.NewRequest("POST", "http://wiki.local"+path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.SetPathValue("name", "alice")
		w := httptest.NewRecorder()
		h(w, withUser(r, "alice"))
		if w.Code < 400 {
			t.Fatalf("%s wasn't refused: %d", path, w.Code)
		}
		return w.Body.String()
	}
	const open = `<details class="settings-new" open>`
	for sent, back := range map[string]string{"viewer": "viewer", "boss": "editor"} {
		page := post("/admin/users/invite", sv.inviteRoute, url.Values{"name": {"bob"}, "role": {sent}})
		_, form, found := strings.Cut(page, open)
		form, _, _ = strings.Cut(form, "</form>")
		if !found || !strings.Contains(form, `role="alert"`) || !strings.Contains(form, `name="name" value="bob"`) || !strings.Contains(form, `<option value="`+back+`" selected>`) {
			t.Errorf("an invite as %s refused shows %s", sent, form)
		}
		if n := strings.Count(page, `role="alert"`); n != 1 {
			t.Errorf("the refusal is said %d times", n)
		}
	}
	page := post("/admin/users/alice/disable", sv.userDisableRoute, nil)
	if strings.Contains(page, open) || strings.Count(page, `role="alert"`) != 1 {
		t.Error("another change's refusal opened Invite user, or isn't said once")
	}
}
