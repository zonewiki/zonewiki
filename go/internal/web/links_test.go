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
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The address of an invite or sign-up link: on the base-url setting when
// there is one; else the admin's link on the address their request came in
// on (https when a proxy says so), and a sign-up mail's the path alone.
func TestLinkAddresses(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

// mailedSignupToken: the token of the sign-up link mailed to
// eve@example.org.
func mailedSignupToken(t *testing.T, wk *wiki.Wiki) string {
	t.Helper()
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
	return token[1]
}

// A sign-up the host's older text was saved over shows its form again,
// saying so, and signs no one in; sent again, it makes the account.
func TestASignupSavedOverShowsItsFormAgain(t *testing.T) {
	wk := raceWiki(t)
	change(t, wk, func(f *settingsfile.File) { f.Set("", "base-url", "https://wiki.example.org") })()
	wk.Store.Cfg.Signup, wk.Store.Cfg.Mail = true, store.MailConfig{Spool: true}
	token, h := mailedSignupToken(t, wk), web(wk).NewHandler()
	post := func(swap func()) *httptest.ResponseRecorder {
		form := url.Values{"username": {"eve"}, "password": {"eve-pw-12"}, "again": {"eve-pw-12"}}.Encode()
		req := httptest.NewRequest("POST", "/welcome/"+token, nil)
		req.Body = &swapBody{r: strings.NewReader(form), swap: swap}
		req.ContentLength = int64(len(form))
		req.Host = "localhost:5000"
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	var saved func()
	w := post(func() { saved = wikitest.SaveOverNext(t, wk) })
	saved()
	if body := w.Body.String(); w.Code != 200 || len(w.Result().Cookies()) != 0 || !strings.Contains(body, "your account wasn&#39;t made") || !strings.Contains(body, `value="eve"`) {
		t.Errorf("saved over: %d, cookies %v, %s", w.Code, w.Result().Cookies(), body)
	}
	if w = post(func() {}); w.Code != http.StatusSeeOther || len(w.Result().Cookies()) == 0 || wk.Store.Settings().Users["eve"] == nil {
		t.Errorf("again: %d, %s", w.Code, w.Body)
	}
}

// A sign-up whose form comes after sign-up was turned off makes no user:
// it is judged at its write (UseSignup).
func TestASignupAfterSignupWentOffMakesNoUser(t *testing.T) {
	t.Parallel()
	wk := raceWiki(t)
	change(t, wk, func(f *settingsfile.File) { f.Set("", "base-url", "https://wiki.example.org") })()
	wk.Store.Cfg.Signup, wk.Store.Cfg.Mail = true, store.MailConfig{Spool: true}
	token := mailedSignupToken(t, wk)
	form := url.Values{"username": {"eve"}, "password": {"eve-pw-12"}, "again": {"eve-pw-12"}}.Encode()
	req := httptest.NewRequest("POST", "/welcome/"+token, nil)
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
	t.Parallel()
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

// A Save of a user's role, groups or mail address refused brings their row
// back open, why once, in it, and its field as it was sent; the row itself
// says what the user still is. Where no mail is sent, and so no address
// field shown, why stands at the top.
func TestARefusedSaveComesBackInItsRow(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	sv := web(wk)
	post := func(user, field, value string, h http.HandlerFunc) (page, row string) {
		r := httptest.NewRequest("POST", "http://wiki.local/admin/users/"+user+"/"+field, strings.NewReader(url.Values{field: {value}, "was": {""}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.SetPathValue("name", user)
		w := httptest.NewRecorder()
		h(w, withUser(r, "alice"))
		page = w.Body.String()
		if w.Code < 400 || strings.Count(page, `role="alert"`) != 1 {
			t.Fatalf("%s's %s = %q: %d, said %d times", user, field, value, w.Code, strings.Count(page, `role="alert"`))
		}
		_, row, _ = strings.Cut(page, `<li data-user="`+user+`"`)
		row, _, _ = strings.Cut(row, "\n  </li>")
		return page, row
	}
	const open = `user-manage" open>`
	if page, row := post("bob", "email", "bob@", sv.userEmailRoute); strings.Contains(page, open) || strings.Contains(row, `role="alert"`) {
		t.Error("an address refused opened a row without its field")
	}
	wikitest.Set(t, &wk.Store.Cfg.Mail.Spool, true)
	for _, c := range []struct {
		user, field, value, back string
		h                        http.HandlerFunc
	}{
		{"alice", "role", "viewer", `<option value="viewer" selected>`, sv.userRoleRoute},
		{"bob", "groups", "nosuch, <b>", `value="nosuch, &lt;b&gt;"`, sv.userGroupsRoute},
		{"bob", "email", "bob@", `value="bob@"`, sv.userEmailRoute},
	} {
		page, row := post(c.user, c.field, c.value, c.h)
		if strings.Count(page, open) != 1 || !strings.Contains(row, open) || !strings.Contains(row, `role="alert"`) || !strings.Contains(row, c.back) || strings.Count(row, " autofocus") != 1 {
			t.Errorf("%s's %s refused shows %s", c.user, c.field, row)
		}
		if role := wk.Store.Settings().Users[c.user].Role; !strings.Contains(row, `<span class="user-role">`+role+`</span>`) {
			t.Errorf("%s's row doesn't say %s any more", c.user, role)
		}
	}
}
