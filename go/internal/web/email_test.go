package web

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// A confirmation link is for one user and one address, for a day.
func TestConfirmToken(t *testing.T) {
	t.Parallel()
	wk := wiki.NewWiki()
	oldKey := wk.SessionKey
	defer func() { wk.SessionKey = oldKey }()
	wk.SessionKey = []byte("a key for the test")
	at := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	wikitest.Set(t, &wk.Store.Clock, func() time.Time { return at })
	token := web(wk).confirmToken("bob", "bob@example.org", at.Add(confirmLifetime))
	if !web(wk).confirms(token, "bob", "bob@example.org") {
		t.Fatal("the link doesn't confirm")
	}
	for what, ok := range map[string]bool{
		"another user":    web(wk).confirms(token, "alice", "bob@example.org"),
		"another address": web(wk).confirms(token, "bob", "robert@example.org"),
		"no address":      web(wk).confirms(token, "bob", ""),
		"cut short":       web(wk).confirms(token[:len(token)-1], "bob", "bob@example.org"),
		"no token":        web(wk).confirms("", "bob", "bob@example.org"),
		"a later end":     web(wk).confirms("9"+token, "bob", "bob@example.org"),
	} {
		if ok {
			t.Errorf("%s confirms", what)
		}
	}
	// A name and an address that run together differently make another link.
	if web(wk).confirms(web(wk).confirmToken("bo", "b\nbob@example.org", at.Add(confirmLifetime)), "bo\nb", "bob@example.org") {
		t.Error("the user and the address aren't told apart")
	}
	at = at.Add(confirmLifetime - time.Second)
	if !web(wk).confirms(token, "bob", "bob@example.org") {
		t.Error("the link ended before its day")
	}
	at = at.Add(time.Second)
	if web(wk).confirms(token, "bob", "bob@example.org") {
		t.Error("the link works after its day")
	}
	wk.SessionKey = []byte("another key")
	at = at.Add(-time.Hour)
	if web(wk).confirms(token, "bob", "bob@example.org") {
		t.Error("a link signed with another key confirms")
	}
}

// Three links a user a day, ten a wiki an hour, kept in a file.
func TestCountMail(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	at := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	wikitest.Set(t, &wk.Store.Clock, func() time.Time { return at })
	count := func(name string) bool {
		t.Helper()
		ok, err := web(wk).countMail("", name, confirmsPerUserDay, confirmsPerWikiHour)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	for i := 0; i < confirmsPerUserDay; i++ {
		if !count("bob") {
			t.Fatalf("bob's link %d isn't sent", i+1)
		}
	}
	if count("bob") {
		t.Error("bob gets a fourth link in a day")
	}
	at = at.Add(23 * time.Hour)
	if count("bob") {
		t.Error("bob gets a fourth link after 23 hours")
	}
	at = at.Add(time.Hour)
	if !count("bob") {
		t.Error("bob gets no link a day later")
	}
	at = at.Add(48 * time.Hour)
	for i := 0; i < confirmsPerWikiHour; i++ {
		if !count("user" + string(rune('a'+i))) {
			t.Fatalf("the wiki's link %d isn't sent", i+1)
		}
	}
	if count("zoe") {
		t.Error("the wiki sends an eleventh link in an hour")
	}
	at = at.Add(time.Hour)
	if !count("zoe") {
		t.Error("the wiki sends no link an hour later")
	}
	// A broken file counts as none, and is written anew.
	if err := os.WriteFile(web(wk).confirmsPath(), []byte("{nonsense"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !count("bob") {
		t.Error("a broken file stops the links")
	}
	// Mailed reset links are counted apart: the confirmations bob had
	// don't stop his resets, nor do his resets his confirmations.
	for i := 0; i < resetsPerUserDay; i++ {
		if ok, err := web(wk).countMail("reset", "bob", resetsPerUserDay, resetsPerWikiHour); err != nil || !ok {
			t.Fatalf("bob's reset %d isn't counted: %v", i+1, err)
		}
	}
	if ok, _ := web(wk).countMail("reset", "bob", resetsPerUserDay, resetsPerWikiHour); ok {
		t.Error("bob gets a fourth reset in a day")
	}
	for i := 1; i < confirmsPerUserDay; i++ { // one was sent after the broken file
		if !count("bob") {
			t.Fatalf("bob's resets stop his confirmation link %d", i+1)
		}
	}
}

// A refused change of the address shows the page with the address typed
// still in its field, escaped, and nothing of the password.
func TestARefusedAddressStaysTyped(t *testing.T) {
	t.Parallel()
	const right, wrong = "the-right-password", "a-wrong-password"
	for _, c := range []struct {
		why, email, password string
		remove               bool
		status               int
	}{
		{"a wrong password", "new@example.org", wrong, false, http.StatusForbidden},
		{"a removal's wrong password", "new@example.org", wrong, true, http.StatusForbidden},
		{"not an address", `a"><script>x</script>`, right, false, http.StatusBadRequest},
		{"none typed", "", wrong, false, http.StatusForbidden},
	} {
		wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword(right)+"\nemail = alice@example.org\n")
		wikitest.Set(t, &wk.Store.Cfg.Mail.Spool, true)
		sv := web(wk)
		post := func() *httptest.ResponseRecorder {
			form := url.Values{"email": {c.email}, "password": {c.password}}
			if c.remove {
				form.Set("remove", "1")
			}
			r := httptest.NewRequest("POST", "/email", strings.NewReader(form.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()
			sv.emailRoute(w, withUser(r, "alice"))
			return w
		}
		check := func(w *httptest.ResponseRecorder, status int) {
			t.Helper()
			_, field, found := strings.Cut(w.Body.String(), `<input type="email" name="email"`)
			field, _, _ = strings.Cut(field, ">")
			want := ` value="` + html.EscapeString(c.email) + `"`
			if w.Code != status || !found || (c.email != "") != strings.Contains(field, " value=") ||
				c.email != "" && !strings.Contains(html.UnescapeString(field), html.UnescapeString(want)) {
				t.Errorf("%s: %d, the field %q", c.why, w.Code, field)
			}
			if body := w.Body.String(); strings.Contains(body, c.password) || strings.Contains(body, "<script>x") {
				t.Errorf("%s: the page has the password, or the address as HTML", c.why)
			}
		}
		check(post(), c.status)
		if c.password != wrong {
			continue
		}
		// The wait after many: the same.
		w := post()
		for i := 0; i < 50 && w.Code == c.status; i++ {
			w = post()
		}
		check(w, http.StatusTooManyRequests)
	}
}

// Mail choices that can't be kept, the user's watch file being unreadable,
// are refused with why, the form's boxes as they were sent, and the file is
// left as it is.
func TestMailChoicesNotKeptAreRefused(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("p")+"\nemail = alice@example.org\n")
	wikitest.Set(t, &wk.Store.Cfg.Mail.Spool, true)
	path := wk.Shared.WatchPath("alice")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	sv := web(wk)
	post := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/notifications", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		sv.mailChoicesRoute(w, withUser(r, "alice"))
		return w
	}
	for _, kinds := range []string{"all=1&mail=assigned&mail=digest", "all=1&mail=comments", "all=1", "on=assigned", "off=assigned"} {
		w := post(kinds)
		if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), html.EscapeString(mailChoicesUnread)) {
			t.Errorf("%q: %d %q", kinds, w.Code, w.Header().Get("Location"))
		}
		for _, kind := range people.MailKinds {
			if on := strings.Contains(w.Body.String(), `value="`+kind+`" checked`); on != strings.Contains(kinds, "mail="+kind) {
				t.Errorf("%q: the box %s is ticked: %v", kinds, kind, on)
			}
		}
		if b, _ := os.ReadFile(path); string(b) != "{not json" {
			t.Fatalf("%q: written over: %q", kinds, b)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if w := post("all=1&mail=assigned"); w.Code != http.StatusSeeOther || w.Header().Get("Location") != notificationsHref+"?done=saved" {
		t.Errorf("without the file: %d %q", w.Code, w.Header().Get("Location"))
	}
}

// The script's one box and the form's whole choice aren't mistaken for each
// other: a request that is neither changes nothing, and never turns all off.
func TestMailChoicesTakeOneBoxOrTheWholeForm(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("p")+"\nemail = alice@example.org\n")
	wikitest.Set(t, &wk.Store.Cfg.Mail.Spool, true)
	sv := web(wk)
	for _, c := range []struct {
		body   string
		status int
		want   []string // of mentioned and digest, on before
	}{
		{"on=assigned", 200, []string{"assigned", "mentioned", "digest"}},
		{"off=mentioned", 200, []string{"digest"}},
		{"all=1&mail=comments", 303, []string{"comments"}},
		{"all=1", 303, nil},
		{"", 400, []string{"mentioned", "digest"}},
		{"mail=assigned", 400, []string{"mentioned", "digest"}},
		{"on=", 400, []string{"mentioned", "digest"}},
		{"off=everything", 400, []string{"mentioned", "digest"}},
		{"off=mentioned&off=digest", 400, []string{"mentioned", "digest"}},
		{"on=assigned&off=digest", 400, []string{"mentioned", "digest"}},
		{"off=digest&mail=assigned", 400, []string{"mentioned", "digest"}},
		{"all=1&off=digest", 400, []string{"mentioned", "digest"}},
	} {
		wk.News.SetMails(wk.Store.Settings(), "alice", []string{"mentioned", "digest"})
		r := httptest.NewRequest("POST", "/notifications", strings.NewReader(c.body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		sv.mailChoicesRoute(w, withUser(r, "alice"))
		if got := wk.Shared.WatchesOf("alice").Mail; w.Code != c.status || !slices.Equal(got, c.want) {
			t.Errorf("%q: %d, kept %v", c.body, w.Code, got)
		}
		for _, kind := range people.MailKinds { // the script's answer shows what is kept
			if on := strings.Contains(w.Body.String(), `value="`+kind+`" checked`); c.status == 200 && on != slices.Contains(c.want, kind) {
				t.Errorf("%q: the box %s is ticked: %v", c.body, kind, on)
			}
		}
	}
}

// Mail choices whose file can't be written (a folder in its place) are
// refused as not saved, not as a file that can't be read.
func TestMailChoicesNotWrittenSayNotSaved(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("p")+"\nemail = alice@example.org\n")
	wikitest.Set(t, &wk.Store.Cfg.Mail.Spool, true)
	editorChoiceUnwritable(t, wk, "alice")
	r := httptest.NewRequest("POST", "/notifications", strings.NewReader("all=1&mail=assigned"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	web(wk).mailChoicesRoute(w, withUser(r, "alice"))
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "couldn&#39;t be saved") {
		t.Errorf("unwritable: %d %q", w.Code, w.Body)
	}
}

// Where an address's link wasn't sent, the admin reads where its user sends
// it again, by the name that tab has on the screen.
func TestUnsentLinkNamesTheNotificationsTab(t *testing.T) {
	t.Parallel()
	for _, done := range []string{"email-unsent", "email-failed"} {
		if said := usersEmailDone(done, "bob"); !strings.HasSuffix(said, " They can send it again on the Notifications tab of their Settings.") {
			t.Errorf("%s: %q", done, said)
		}
	}
}
