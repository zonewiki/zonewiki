package wiki

import (
	"os"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/settingsfile"
)

// An old no-login line is ignored: a start logs it, a reload logs it
// once where it brings it (not again at the next), and any write of the
// file drops it (a locale set, a password written).
func TestNoLoginLineLoggedAndDroppedAtAWrite(t *testing.T) {
	const said = "has a no-login line, which is ignored"
	wk, path := configWiki(t, "password = "+people.HashPassword("old-password")+"\nno-login = yes\n")
	if out := plaintest.StderrOf(t, func() { wk.Store.WarnNoLoginIgnored(nil, wk.Store.Settings()) }); !strings.Contains(out, said) ||
		!strings.Contains(out, "setup page") || !strings.Contains(out, "ZONE_PUBLIC") || strings.Contains(out, "without users") {
		t.Errorf("start: %q", out)
	}
	reload := func(text string) string {
		t.Helper()
		if err := settingsfile.Write(path, text); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, time.Now(), time.Now().Add(time.Duration(len(text))*time.Second)); err != nil {
			t.Fatal(err)
		}
		return plaintest.StderrOf(t, func() { wk.Spaces.ReloadSettings() })
	}
	users := "[user maria]\npassword = " + people.HashPassword("pw") + "\n"
	if out := reload(users); strings.Contains(out, "no-login") || wk.Store.Settings().Users["maria"] == nil {
		t.Errorf("users, no line: %q %q", out, wk.Store.SettingsError())
	}
	if out := reload("no-login = yes\n" + users); !strings.Contains(out, said) || wk.Store.SettingsError() != "" {
		t.Errorf("a reload that brings it: %q %q", out, wk.Store.SettingsError())
	}
	if out := reload("no-login = yes\nlocale = de\n" + users); strings.Contains(out, "no-login") || wk.Store.Settings().Locale != "de" {
		t.Errorf("a reload that keeps it: %q %q", out, wk.Store.SettingsError())
	}
	f, err := people.ReadConfigFile(path)
	if err != nil || f == nil {
		t.Fatal(err)
	}
	f.Set("", "locale", "fr")
	if err := wk.Spaces.SaveConfig(f); err != nil {
		t.Fatal(err)
	}
	if f, err = people.ReadConfigFile(path); err != nil || f == nil {
		t.Fatal(err)
	}
	if _, set := f.Top["no-login"]; set || f.Top["locale"].Value != "fr" || f.User("maria") == nil {
		t.Errorf("after a write: %q", f.Text())
	}
}
