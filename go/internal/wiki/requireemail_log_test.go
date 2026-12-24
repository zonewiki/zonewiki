package wiki

import (
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/settingsfile"
)

// require-email's warning that it does nothing is logged when why it does
// nothing changes: without users at the start, without mail once the
// first users come, and not again at a reload that changes neither.
func TestRequireEmailIdleLoggedAsItsReasonChanges(t *testing.T) {
	wk, path := configWiki(t, "require-email = yes\n")
	const noUsers, noMail = "has none (zonewiki user add NAME)", "does nothing without mail"
	if out := plaintest.StderrOf(t, func() { wk.Store.WarnRequireEmailIdle(nil, wk.Store.Settings()) }); !strings.Contains(out, noUsers) {
		t.Errorf("start without users: %q", out)
	}
	reload := func(text string) string {
		if err := settingsfile.Write(path, text); err != nil {
			t.Fatal(err)
		}
		return plaintest.StderrOf(t, func() { wk.Spaces.ReloadSettings() })
	}
	users := "require-email = yes\n[user bob]\npassword = " + people.HashPassword("p") + "\n"
	if out := reload(users); !strings.Contains(out, noMail) || !wk.Store.Settings().RequireEmail || wk.Store.Settings().Users == nil {
		t.Errorf("the first users: %q %q", out, wk.Store.SettingsError())
	}
	if out := reload("locale = de\n" + users); strings.Contains(out, "require-email") || wk.Store.Settings().Locale != "de" {
		t.Errorf("a reload that changes neither: %q %q", out, wk.Store.SettingsError())
	}
}
