package main

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The address of an invite or sign-up link: on the base-url setting when
// there is one; else the admin's link on the address their request came in
// on (https when a proxy says so), and a sign-up mail's the path alone.
func TestLinkAddresses(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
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
