package wiki_test

import (
	"os"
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
// never of a shared account, and only where the deployment sends mail.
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
	wk, _ := wikitest.ConfigWiki(t, "require-email = yes\n"+
		"[user nobody]\npassword = "+hash+"\n[user waits]\npassword = "+hash+"\nemail-pending = w@example.org\n"+
		"[user has]\npassword = "+hash+"\nemail = h@example.org\n[user desk]\npassword = "+hash+"\nshared = yes\n")
	on := wk.Settings()
	if got := people.SettingsChange(off, on); !strings.Contains(got, "require-email") {
		t.Errorf("change: %q", got)
	}
	if !slices.Contains(people.HostKeys, "require-email") {
		t.Error("require-email is the host's: an import leaves it out")
	}
	if wk.NeedsEmail(on, on.Users["nobody"]) {
		t.Error("NeedsEmail without mail in the deployment")
	}
	wikitest.Set(t, &wk.Cfg.Mail.Spool, true)
	for name, want := range map[string]bool{"nobody": true, "waits": true, "has": false, "desk": false, "gone": false} {
		if got := wk.NeedsEmail(on, on.Users[name]); got != want {
			t.Errorf("NeedsEmail(%s) = %v", name, got)
		}
	}
	offUsers := wikitest.Must(people.LoadSettings(wikitest.MustParse(t, "[user nobody]\npassword = "+hash+"\n")))
	if wk.NeedsEmail(offUsers, offUsers.Users["nobody"]) {
		t.Error("NeedsEmail without require-email")
	}
}

// require-email without mail: the start and a reload take it (only the
// running Zonewiki knows whether it has mail, and NeedsEmail holds no one
// then); a write of the running Zonewiki that turns it on is refused,
// with mail it goes, and any other change of a file that has it on goes.
func TestRequireEmailWithoutMail(t *testing.T) {
	dir := t.TempDir()
	if err := settingsfile.Write(filepath.Join(dir, ".zone", "config"), "require-email = yes\n"); err != nil {
		t.Fatal(err)
	}
	if _, s, err := wiki.NewWiki().LoadConfig(func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }); err != nil || !s.RequireEmail {
		t.Errorf("start without mail: %v", err)
	}

	wk, path := wikitest.ConfigWiki(t, "locale = de\n")
	turnOn := func(f *settingsfile.File) error { f.Set("", "require-email", "yes"); return nil }
	if err := wk.ChangeSettings("", turnOn); err == nil || !strings.Contains(err.Error(), "require-email = yes, which needs mail") {
		t.Errorf("turned on without mail: %v", err)
	}
	if b, _ := os.ReadFile(path); wk.Settings().RequireEmail || strings.Contains(string(b), "require-email") {
		t.Fatal("turned on without mail: taken")
	}
	wikitest.Rewrite(t, path, "locale = de\nrequire-email = yes\n")
	wk.ReloadSettings()
	if !wk.Settings().RequireEmail || wk.SettingsError() != "" {
		t.Fatalf("reload without mail: %q", wk.SettingsError())
	}
	if err := wk.ChangeSettings("", func(f *settingsfile.File) error { f.Set("", "locale", "fr"); return nil }); err != nil {
		t.Errorf("another change beside it without mail: %v", err)
	}
	if s := wk.Settings(); s.Locale != "fr" || !s.RequireEmail {
		t.Errorf("another change beside it without mail: %q %v", s.Locale, s.RequireEmail)
	}

	wk, _ = wikitest.ConfigWiki(t, "locale = de\n")
	wikitest.Set(t, &wk.Cfg.Mail.Spool, true)
	if err := wk.ChangeSettings("", turnOn); err != nil || !wk.Settings().RequireEmail {
		t.Errorf("turned on with mail: %v", err)
	}
}
