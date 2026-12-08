package wiki_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// require-email: read as yes or no, off unless set, named in the log's
// line of a change, the host's (an import leaves it out), and asked of a
// user by NeedsEmail: only with users, only without a confirmed address,
// never of a shared account.
func TestRequireEmailSetting(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{"": false, "require-email = yes\n": true, "require-email = no\n": false} {
		s, err := people.LoadSettings(wikitest.MustParse(t, text))
		if err != nil || s.RequireEmail != want {
			t.Errorf("%q: %v, %v", text, s.RequireEmail, err)
		}
	}
	if _, err := people.LoadSettings(wikitest.MustParse(t, "require-email = always\n")); err == nil ||
		!strings.Contains(err.Error(), "line 1: require-email = always isn't yes or no") {
		t.Errorf("always: %v", err)
	}
	off := wikitest.Must(people.LoadSettings(wikitest.MustParse(t, "")))
	hash := people.HashPassword("p")
	on := wikitest.Must(people.LoadSettings(wikitest.MustParse(t, "require-email = yes\n"+
		"[user nobody]\npassword = "+hash+"\n[user waits]\npassword = "+hash+"\nemail-pending = w@example.org\n"+
		"[user has]\npassword = "+hash+"\nemail = h@example.org\n[user desk]\npassword = "+hash+"\nshared = yes\n")))
	if got := people.SettingsChange(off, on); !strings.Contains(got, "require-email") {
		t.Errorf("change: %q", got)
	}
	if !slices.Contains(people.HostKeys, "require-email") {
		t.Error("require-email is the host's: an import leaves it out")
	}
	for name, want := range map[string]bool{"nobody": true, "waits": true, "has": false, "desk": false, "gone": false} {
		if got := on.NeedsEmail(on.Users[name]); got != want {
			t.Errorf("NeedsEmail(%s) = %v", name, got)
		}
	}
	offUsers := wikitest.Must(people.LoadSettings(wikitest.MustParse(t, "[user nobody]\npassword = "+hash+"\n")))
	if offUsers.NeedsEmail(offUsers.Users["nobody"]) {
		t.Error("NeedsEmail without require-email")
	}
}

// require-email needs mail: a start without it refuses the file, and so
// does a reload that turns it on, keeping the settings from before.
func TestRequireEmailNeedsMail(t *testing.T) {
	dir := t.TempDir()
	if err := settingsfile.Write(filepath.Join(dir, ".zone", "config"), "require-email = yes\n"); err != nil {
		t.Fatal(err)
	}
	env := func(kv ...string) func(string) string {
		m := map[string]string{"ZONE_DATA": dir}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	if _, _, err := wiki.NewWiki().LoadConfig(env()); err == nil || !strings.Contains(err.Error(), "require-email = yes, which needs mail") {
		t.Errorf("start without mail: %v", err)
	}
	if _, s, err := wiki.NewWiki().LoadConfig(env("ZONE_MAIL_SPOOL", "1")); err != nil || !s.RequireEmail {
		t.Errorf("start with mail: %v", err)
	}

	wk, path := wikitest.ConfigWiki(t, "locale = de\n")
	before := wk.Settings()
	wikitest.Rewrite(t, path, "locale = de\nrequire-email = yes\n")
	wk.ReloadSettings()
	if wk.Settings() != before || !strings.Contains(wk.SettingsError(), "require-email = yes, which needs mail") {
		t.Fatalf("reload without mail: took it, %q", wk.SettingsError())
	}
	wikitest.Set(t, &wk.Cfg.Mail.Spool, true)
	wikitest.Rewrite(t, path, "locale = de\nrequire-email = yes\n\n")
	wk.ReloadSettings()
	if !wk.Settings().RequireEmail || wk.SettingsError() != "" {
		t.Fatalf("reload with mail: %q", wk.SettingsError())
	}
}
