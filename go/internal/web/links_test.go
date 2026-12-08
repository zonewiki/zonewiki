package web

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The address of an invite or sign-up link: on the base-url setting when
// there is one; else the admin's link on the address their request came in
// on (https when a proxy says so), and a sign-up mail's the path alone.
func TestLinkAddresses(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	wk.Settings().Users["alice"].Role = people.RoleAdmin // who makes links
	shown := regexp.MustCompile(`<code class="users-link">([^<]*)</code>`)
	for i, c := range []struct {
		base, proto, want string
	}{
		{"", "", "http://wiki.local/welcome/"},
		{"", "https", "https://wiki.local/welcome/"},
		{"https://wiki.example.org", "", "https://wiki.example.org/welcome/"},
	} {
		wk.Settings().BaseURL = c.base
		form := url.Values{"name": {"dave" + wiki.Itoa(i)}, "role": {"editor"}}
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
	wk.Cfg.Mail = wiki.MailConfig{Spool: true}
	outbox := filepath.Join(wk.Cfg.Data, ".zone", "outbox")
	for i, c := range []struct{ base, want string }{
		{"", "\n\n/welcome/"},
		{"https://wiki.example.org", "\n\nhttps://wiki.example.org/welcome/"},
	} {
		wk.Settings().BaseURL = c.base
		_ = os.RemoveAll(outbox)
		if err := wk.MailSignup(wk.Settings(), "eve"+wiki.Itoa(i)+"@example.org"); err != nil {
			t.Fatal(err)
		}
		files, _ := os.ReadDir(outbox)
		if len(files) != 1 {
			t.Fatalf("base %q: %d mails", c.base, len(files))
		}
		b, _ := os.ReadFile(filepath.Join(outbox, files[0].Name()))
		var mail wiki.SpooledMail
		if err := json.Unmarshal(b, &mail); err != nil {
			t.Fatal(err)
		}
		if !regexp.MustCompile(regexp.QuoteMeta(c.want) + `[0-9a-f]{64}\n\n`).MatchString(mail.Body) {
			t.Errorf("base %q: mail %q, want %s<token>", c.base, mail.Body, c.want)
		}
	}
}

// An invite made by an admin who is lowered while the link is used: the
// link is ended (endFormerAdminsLinks), and the invite makes no user:
// it is judged at its write (UseLink).
func TestAnInviteOfALoweredAdminMakesNoUser(t *testing.T) {
	wk := raceWiki(t)
	sv := web(wk)
	token, err := wk.MakeLink(wk.Settings(), "invite", "eve", people.RoleAdmin, "bob")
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
	if wk.LatestSettings().IsAdmin("bob") {
		t.Fatal("bob wasn't lowered")
	}
	if u := wk.LatestSettings().Users["eve"]; u != nil {
		t.Errorf("an invite of a lowered admin made %s (admin %v)", u.Name, wk.LatestSettings().IsAdmin("eve"))
	}
}

// An invite revoked while its form is on the way (a body held open as
// long as one likes) makes no user: it is judged at its write (UseLink).
func TestARevokedInviteMakesNoUser(t *testing.T) {
	wk := raceWiki(t)
	sv := web(wk)
	token, err := wk.MakeLink(wk.Settings(), "invite", "eve", people.RoleAdmin, "bob")
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{"password": {"eve-pw-12"}, "again": {"eve-pw-12"}}.Encode()
	req := httptest.NewRequest("POST", "/welcome/"+token, nil)
	req.Body = &swapBody{r: strings.NewReader(form), swap: func() {
		if found, err := wk.RevokeLink("eve"); !found || err != nil {
			t.Errorf("revoke: %v %v", found, err)
		}
	}}
	req.ContentLength = int64(len(form))
	req.Host = "localhost:5000"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	sv.NewHandler().ServeHTTP(httptest.NewRecorder(), req)
	if wk.LatestSettings().Users["eve"] != nil {
		t.Error("a revoked invite made its user")
	}
}

// A sign-up whose form comes after sign-up was turned off makes no user:
// it is judged at its write (UseSignup).
func TestASignupAfterSignupWentOffMakesNoUser(t *testing.T) {
	wk := raceWiki(t)
	change(t, wk, func(f *settingsfile.File) { f.Set("", "base-url", "https://wiki.example.org") })()
	wk.Cfg.Signup, wk.Cfg.Mail = true, wiki.MailConfig{Spool: true}
	if err := wk.MailSignup(wk.Settings(), "eve@example.org"); err != nil {
		t.Fatal(err)
	}
	outbox := filepath.Join(wk.Cfg.Data, ".zone", "outbox")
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
	if wk.LatestSettings().Users["eve"] != nil {
		t.Error("a sign-up after sign-up went off made its user")
	}
}

// A sign-up link sent twice at once (two tabs, two names): the first
// makes its user and spends the link, the second makes none, as it is
// asked again at its write whether the link is still there.
func TestASignupLinkSpentMeanwhileMakesNoSecondUser(t *testing.T) {
	wk := raceWiki(t)
	change(t, wk, func(f *settingsfile.File) { f.Set("", "base-url", "https://wiki.example.org") })()
	wk.Cfg.Signup, wk.Cfg.Mail = true, wiki.MailConfig{Spool: true}
	if err := wk.MailSignup(wk.Settings(), "eve@example.org"); err != nil {
		t.Fatal(err)
	}
	outbox := filepath.Join(wk.Cfg.Data, ".zone", "outbox")
	files, _ := os.ReadDir(outbox)
	if len(files) != 1 {
		t.Fatalf("%d mails", len(files))
	}
	b, _ := os.ReadFile(filepath.Join(outbox, files[0].Name()))
	token := regexp.MustCompile(`/welcome/([0-9a-f]{64})`).FindStringSubmatch(string(b))
	if token == nil {
		t.Fatalf("no link in %s", b)
	}
	link := wk.FindLink(token[1])
	if link == nil {
		t.Fatal("no link stored")
	}
	if _, _, err := wk.UseSignup(link, "eve", "eve-pw-12"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := wk.UseSignup(link, "mallory", "mallory-pw-12"); err == nil || wk.LatestSettings().Users["mallory"] != nil {
		t.Errorf("a spent sign-up link made a second user (%v)", err)
	}
}
